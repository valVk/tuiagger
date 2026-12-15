package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"

	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/postman"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

// commands are the subcommands; args excludes the command's own name.
var commands = map[string]func(args []string, stdout, stderr io.Writer) error{
	"import":   importCommand,
	"init":     initCommand,
	"run":      runCommand,
	"validate": validateCommand,
}

// errReported fails a command that has already said why.
var errReported = errors.New("")

// stdin is a variable so that tests can answer init's questions.
var stdin io.Reader = os.Stdin

// isCollection reports whether a lone argument names an existing collection
// rather than a subcommand.
func isCollection(args []string) bool {
	if len(args) != 1 {
		return false
	}
	collection, err := storage.ResolveCollection(args[0])
	return err == nil && collection != nil
}

// parseArgs separates positional arguments from flags. flags maps each
// flag's name to whether it takes a value.
func parseArgs(args []string, flags map[string]bool) (positional []string, values map[string]string, err error) {
	values = map[string]string{}
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "--") {
			positional = append(positional, args[i])
			continue
		}
		name, value, hasValue := strings.Cut(args[i], "=")
		takesValue, known := flags[name]
		switch {
		case !known:
			return nil, nil, fmt.Errorf("unknown option %s", name)
		case !takesValue && hasValue:
			return nil, nil, fmt.Errorf("%s takes no value", name)
		case takesValue && !hasValue:
			if i++; i >= len(args) {
				return nil, nil, fmt.Errorf("%s needs a value", name)
			}
			value = args[i]
		}
		values[name] = value
	}
	return positional, values, nil
}

func importCommand(args []string, stdout, stderr io.Writer) error {
	positional, flags, err := parseArgs(args, map[string]bool{"--force": false})
	if err != nil {
		return err
	}
	if len(positional) != 2 {
		return errors.New("usage: tuiagger import <name> <file-or-url> [--force]")
	}
	name, source := positional[0], positional[1]
	_, force := flags["--force"]

	data, err := openapi.Load(source)
	if err != nil {
		return err
	}
	switch postman.Detect(data) {
	case postman.CollectionFile:
		return importPostmanCollection(name, data, stdout, stderr)
	case postman.EnvironmentFile:
		return importPostmanEnvironment(name, data, stdout)
	}

	// A file may move, but relative $refs need to know where it was.
	if !strings.Contains(source, "://") {
		if source, err = filepath.Abs(source); err != nil {
			return err
		}
	}
	parsed, err := openapi.Parse(data, source)
	if err != nil {
		return fmt.Errorf("not imported: %w", err)
	}
	if _, err := storage.CreateCollection(name, data, source, force); err != nil {
		if errors.Is(err, storage.ErrCollectionExists) {
			return fmt.Errorf("collection %s already exists; --force replaces its spec and keeps everything else", name)
		}
		return err
	}
	fmt.Fprintf(stdout, "Imported %s %s: %d operations\n", parsed.Spec.Info.Title, parsed.Spec.Info.Version, len(parsed.Endpoints))
	if len(parsed.Problems) > 0 {
		fmt.Fprintf(stdout, "The spec has %d problems, see: tuiagger validate %s\n", len(parsed.Problems), name)
	}
	fmt.Fprintf(stdout, "Open it with: tuiagger %s\n", name)
	return nil
}

func importPostmanCollection(name string, data []byte, stdout, stderr io.Writer) error {
	imported, err := postman.ParseCollection(data)
	if err != nil {
		return err
	}
	// Requests can be added to an API's collection as well as to a new one.
	_, err = storage.CreateCollection(name, openapi.Minimal(cmp.Or(imported.Name, name), "1.0", ""), "", false)
	if err != nil && !errors.Is(err, storage.ErrCollectionExists) {
		return err
	}
	store, err := openStore(name)
	if err != nil {
		return err
	}
	added, err := imported.Merge(store)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Imported %d requests from %s", added, request.Printable(imported.Name))
	if skipped := len(imported.Requests) - added; skipped > 0 {
		fmt.Fprintf(stdout, ", %d were already there", skipped)
	}
	fmt.Fprintln(stdout)
	if n := len(imported.Variables); n > 0 {
		fmt.Fprintf(stdout, "%d variables are in the environment %q\n", n, request.Printable(imported.Name))
	}
	if imported.Scripts > 0 {
		fmt.Fprintf(stdout, "%d requests run scripts; read them (< and >) if you don't trust the collection\n", imported.Scripts)
	}
	for _, warning := range imported.Warnings {
		fmt.Fprintln(stderr, "Warning:", request.Printable(warning))
	}
	fmt.Fprintf(stdout, "Open it with: tuiagger %s\n", name)
	return nil
}

func importPostmanEnvironment(name string, data []byte, stdout io.Writer) error {
	env, err := postman.ParseEnvironment(data)
	if err != nil {
		return err
	}
	store, err := openStore(name)
	if err != nil {
		return err
	}
	if err := postman.MergeEnvironment(store, env); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Imported environment %q with %d variables into %s\n", request.Printable(env.Name), len(env.Variables), name)
	return nil
}

// openStore opens the data files of an existing named collection.
func openStore(name string) (*storage.Store, error) {
	collection, err := storage.ResolveCollection(name)
	if err != nil {
		return nil, err
	}
	if collection == nil || collectionDir(collection) == "" {
		return nil, fmt.Errorf("there is no collection called %s", name)
	}
	return storage.NewStore(collectionDir(collection), "")
}

func initCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: tuiagger init <name>")
	}
	name := args[0]
	if existing, err := storage.ResolveCollection(name); err == nil && existing != nil && collectionDir(existing) != "" {
		return fmt.Errorf("collection %s already exists", name)
	}
	input := bufio.NewReader(stdin)
	ask := func(question, fallback string) (string, error) {
		fmt.Fprint(stdout, question)
		if fallback != "" {
			fmt.Fprintf(stdout, " [%s]", fallback)
		}
		fmt.Fprint(stdout, ": ")
		answer, err := input.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return cmp.Or(strings.TrimSpace(answer), fallback), nil
	}
	title, err := ask("Title", name)
	if err != nil {
		return err
	}
	version, err := ask("Version", "1.0.0")
	if err != nil {
		return err
	}
	server, err := ask("Server URL", "http://localhost:8080")
	if err != nil {
		return err
	}
	collection, err := storage.CreateCollection(name, openapi.Minimal(title, version, server), "", false)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "\nCreated %s\nAdd operations there, or open it and press m to build requests: tuiagger %s\n", collection.Source, name)
	return nil
}

func validateCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: tuiagger validate <collection-or-spec>")
	}
	_, parsed, ok := loadCollection(args[0], stderr)
	if !ok {
		return errReported
	}
	for _, problem := range parsed.Problems {
		fmt.Fprintln(stdout, request.Printable(problem))
	}
	if len(parsed.Problems) > 0 {
		fmt.Fprintf(stderr, "%d problems\n", len(parsed.Problems))
		return errReported
	}
	fmt.Fprintf(stdout, "No problems in %d operations\n", len(parsed.Endpoints))
	return nil
}

func runCommand(args []string, stdout, stderr io.Writer) error {
	positional, flags, err := parseArgs(args, map[string]bool{"--env": true, "--bail": false})
	if err != nil {
		return err
	}
	if len(positional) < 1 || len(positional) > 2 {
		return errors.New("usage: tuiagger run <collection> [filter] [--env <name>] [--bail]")
	}
	collection, parsed, ok := loadCollection(positional[0], stderr)
	if !ok {
		return errReported
	}
	store, err := storage.NewStore(collectionDir(collection), "")
	if err != nil {
		return err
	}

	filter := ""
	if len(positional) == 2 {
		filter = strings.ToLower(positional[1])
	}
	requests := slices.DeleteFunc(store.LoadSavedRequests().Requests, func(r storage.SavedRequest) bool {
		return !strings.Contains(strings.ToLower(r.Tag+"\n"+r.Name+"\n"+r.Method+" "+r.Path), filter)
	})
	if len(requests) == 0 {
		return errors.New("no saved requests to run")
	}

	env := runner.ActiveEnvironment(store)
	if name, ok := flags["--env"]; ok {
		environments := store.LoadEnvironments().Environments
		i := slices.IndexFunc(environments, func(e storage.Environment) bool { return e.Name == name })
		if i < 0 {
			return fmt.Errorf("there is no environment called %s", name)
		}
		env = runner.Environment{Name: name, Vars: environments[i].Variables}
	}
	// Changes to variables carry over to the next request but aren't saved,
	// so that every run starts from the same state.
	vars := map[string]string{}
	for key, value := range env.Vars {
		vars[key] = value
	}
	env.Vars = vars

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client := request.ClientFor(store.LoadSettings())
	credentials := runner.Credentials(store)
	_, bail := flags["--bail"]
	failed, done := 0, 0
	for _, saved := range requests {
		if ctx.Err() != nil || (bail && failed > 0) {
			break
		}
		result := runner.Run(ctx, client, env, runner.FromSaved(saved.Name, saved.ManualRequestState, parsed.Spec, 0, credentials))
		for key, value := range result.Set {
			vars[key] = value
		}
		for _, key := range result.Unset {
			delete(vars, key)
		}
		done++
		if result.Failed() {
			failed++
		}
		printResult(stdout, saved, result)
	}
	fmt.Fprintf(stdout, "\n%d passed, %d failed", done-failed, failed)
	if skipped := len(requests) - done; skipped > 0 {
		fmt.Fprintf(stdout, ", %d skipped", skipped)
	}
	fmt.Fprintln(stdout)
	if failed > 0 || done < len(requests) {
		return errReported
	}
	return nil
}

func printResult(w io.Writer, saved storage.SavedRequest, result runner.Result) {
	verdict := "PASS"
	if result.Failed() {
		verdict = "FAIL"
	}
	status := fmt.Sprintf("%d %dms", result.Response.Status, result.Response.TimeMs)
	if result.Response.Status == 0 {
		status = "no response"
	}
	fmt.Fprintf(w, "%s  %s  %s %s  %s\n", verdict, request.Printable(saved.Name), saved.Method, request.Printable(saved.Path), status)
	indent := func(prefix, text string) {
		fmt.Fprintf(w, "      %s%s\n", prefix, strings.ReplaceAll(text, "\n", "\n      "))
	}
	if result.Response.Error != "" {
		indent("", result.Response.Error)
	}
	for _, test := range result.Tests {
		if test.Error == "" {
			indent("pass  ", test.Name)
		} else {
			indent("FAIL  ", test.Name+": "+test.Error)
		}
	}
	if result.ScriptError != "" {
		indent("", result.ScriptError)
	}
	for _, line := range result.Console {
		indent("> ", line)
	}
}
