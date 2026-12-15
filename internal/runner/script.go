package runner

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/valVK/tuiagger/internal/request"
)

//go:embed prelude.js
var preludeSource string

var prelude = goja.MustCompile("prelude.js", preludeSource, true)

// Limits for one script. Scripts come from the user or an imported
// collection and can only compute: they have no file or network access.
var scriptTimeout = 2 * time.Second

const (
	maxCallStack    = 2000
	maxConsoleLines = 200
)

// Test is the outcome of one pm.test call; Error is empty if it passed.
type Test struct {
	Name  string
	Error string
}

// variables is what scripts and {{references}} of one request see.
type variables struct {
	env    map[string]string // the active environment, with changes applied
	locals map[string]string // pm.variables.set: for this request only
	set    map[string]string
	unset  map[string]bool
}

func newVariables(env map[string]string) *variables {
	v := &variables{env: maps.Clone(env), locals: map[string]string{}, set: map[string]string{}, unset: map[string]bool{}}
	if v.env == nil {
		v.env = map[string]string{}
	}
	return v
}

func (v *variables) all() map[string]string {
	out := maps.Clone(v.env)
	maps.Copy(out, v.locals)
	return out
}

func (v *variables) setEnv(key, value string) {
	v.env[key], v.set[key] = value, value
	delete(v.unset, key)
}

func (v *variables) unsetEnv(key string) {
	delete(v.env, key)
	delete(v.set, key)
	v.unset[key] = true
}

// draft is a request as scripts see it: {{references}} are unresolved until
// the pre-request script has run.
type draft struct {
	Method  string        `json:"method"`
	URL     string        `json:"url"`
	Headers []draftHeader `json:"headers"`
	Body    string        `json:"body"`
}

type draftHeader struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// runScript executes source and returns the request as it left it. resp is
// nil in a pre-request script.
func (r *Result) runScript(ctx context.Context, title, source string, req draft, vars *variables, envName string, resp *request.Response) (out draft, err error) {
	// A bug in the interpreter must not take the app down with it.
	defer func() {
		if p := recover(); p != nil {
			out, err = req, fmt.Errorf("%s: %v", title, p)
		}
	}()
	program, err := goja.Compile(title, "(function () { "+source+"\n})()", false)
	if err != nil {
		return req, fmt.Errorf("%s: %w", title, err)
	}

	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStack)
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(errors.New("cancelled")) })
	defer stop()
	timer := time.AfterFunc(scriptTimeout, func() { vm.Interrupt(fmt.Errorf("stopped after %s", scriptTimeout)) })
	defer timer.Stop()

	lookup := func(values func() map[string]string) func(string) any {
		return func(key string) any {
			if value, ok := values()[key]; ok {
				return value
			}
			return goja.Undefined()
		}
	}
	requestJSON, err := json.Marshal(req)
	if err != nil {
		return req, err
	}
	host := map[string]any{
		"name":    r.Name,
		"envName": envName,
		"request": string(requestJSON),
		"log":     r.log,
		"test": func(name, failure string) {
			r.Tests = append(r.Tests, Test{Name: oneLine(name), Error: oneLine(failure)})
		},
		"environment": map[string]any{
			"get": lookup(func() map[string]string { return vars.env }), "set": vars.setEnv, "unset": vars.unsetEnv,
		},
		"locals": map[string]any{
			"get": lookup(vars.all),
			"set": func(key, value string) { vars.locals[key] = value }, "unset": func(key string) { delete(vars.locals, key) },
		},
		"variables": func() string {
			text, _ := json.Marshal(vars.all()) // a string map can't fail
			return string(text)
		},
		"replaceIn": func(text string) string { return request.Interpolate(text, vars.all()) },
		"btoa":      func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) },
		"atob": func(text string) (string, error) {
			data, err := base64.StdEncoding.DecodeString(text)
			return string(data), err
		},
	}
	if resp != nil {
		meta := map[string]any{"code": resp.Status, "status": resp.StatusText, "time": resp.TimeMs, "size": len(resp.Raw)}
		headers := []draftHeader{}
		for _, name := range slices.Sorted(maps.Keys(resp.Headers)) {
			headers = append(headers, draftHeader{name, strings.ReplaceAll(resp.Headers[name], "\n", ", ")})
		}
		meta["headers"] = headers
		metaJSON, err := json.Marshal(meta)
		if err != nil {
			return req, err
		}
		host["response"] = string(metaJSON)
		host["responseText"] = func() string { return string(resp.Raw) }
	}

	setup, err := vm.RunProgram(prelude)
	if err != nil {
		return req, err
	}
	install, _ := goja.AssertFunction(setup)
	exported, err := install(goja.Undefined(), vm.ToValue(host))
	if err != nil {
		return req, err
	}
	if _, err := vm.RunProgram(program); err != nil {
		return req, fmt.Errorf("%s: %s", title, scriptError(err))
	}
	export, _ := goja.AssertFunction(exported)
	text, err := export(goja.Undefined())
	if err != nil {
		return req, fmt.Errorf("%s: %s", title, scriptError(err))
	}
	if err := json.Unmarshal([]byte(text.String()), &out); err != nil {
		return req, fmt.Errorf("%s: %w", title, err)
	}
	return out, nil
}

// scriptError leaves out goja's stack trace except for the script's line.
func scriptError(err error) string {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		return fmt.Sprint(interrupted.Value())
	}
	var exception *goja.Exception
	if errors.As(err, &exception) {
		message := exception.Value().String()
		for _, frame := range exception.Stack() {
			if name := frame.SrcName(); name != "prelude.js" && frame.Position().Line > 0 {
				return fmt.Sprintf("line %d: %s", frame.Position().Line, message)
			}
		}
		return message
	}
	return err.Error()
}

func (r *Result) log(text string) {
	for line := range strings.SplitSeq(request.Printable(text), "\n") {
		switch {
		case len(r.Console) < maxConsoleLines:
			r.Console = append(r.Console, line)
		case len(r.Console) == maxConsoleLines:
			r.Console = append(r.Console, "(more output omitted)")
		}
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(request.Printable(s)), " ")
}
