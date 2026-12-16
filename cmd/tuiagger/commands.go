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
	"slices"
	"strings"

	"github.com/valVK/tuiagger/internal/openapi"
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

// importCommand adds one or more specs to a project, creating it if needed.
func importCommand(args []string, stdout, stderr io.Writer) error {
	positional, flags, err := parseArgs(args, map[string]bool{"--force": false})
	if err != nil {
		return err
	}
	if len(positional) < 2 {
		return errors.New("usage: tuiagger import <name> <file-or-url>... [--force]")
	}
	name, sources := positional[0], positional[1:]
	_, force := flags["--force"]
	if force && len(sources) > 1 {
		return errors.New("--force replaces the first spec of the project, so it takes only one")
	}

	// Nothing is stored unless every spec can be read.
	specs := make([]*openapi.ParsedSpec, len(sources))
	contents := make([][]byte, len(sources))
	for i := range sources {
		if sources[i], contents[i], specs[i], err = runner.FetchSpec(sources[i]); err != nil {
			return fmt.Errorf("nothing imported: %w", err)
		}
	}

	existing, _ := storage.ResolveCollection(name)
	isNew := existing == nil || collectionDir(existing) == ""
	for i, parsed := range specs {
		what := ""
		switch {
		case i == 0 && (isNew || force):
			if _, err := storage.CreateCollection(name, contents[i], sources[i], !isNew); err != nil {
				return err
			}
		default:
			store, err := openStore(name)
			if err != nil {
				return err
			}
			c, updated, err := store.ImportCollection(runner.SpecTitle(parsed), sources[i], contents[i])
			if err != nil {
				return err
			}
			what = " as collection " + request.Printable(c.Name)
			if updated {
				what = " into the existing collection " + request.Printable(c.Name)
			}
		}
		fmt.Fprintf(stdout, "Imported %s %s%s: %d operations\n", request.Printable(parsed.Spec.Info.Title), request.Printable(parsed.Spec.Info.Version), what, len(parsed.Endpoints))
		if len(parsed.Problems) > 0 {
			fmt.Fprintf(stdout, "The spec has %d problems, see: tuiagger validate %s\n", len(parsed.Problems), sources[i])
		}
	}
	fmt.Fprintf(stdout, "Open it with: tuiagger %s\n", name)
	return nil
}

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
	project, parsed, ok := loadCollection(args[0], stderr)
	if !ok {
		return errReported
	}
	problems, operations := 0, 0
	check := func(prefix string, spec *openapi.ParsedSpec) {
		for _, problem := range spec.Problems {
			fmt.Fprintln(stdout, request.Printable(prefix+problem))
		}
		problems += len(spec.Problems)
		operations += len(spec.Endpoints)
	}
	if project.Source == "" {
		parsed = nil // a stand-in
	}
	first := func(prefix string) {
		if parsed != nil {
			check(prefix, parsed)
		}
	}
	if dir := collectionDir(project); dir != "" {
		store, err := storage.NewStore(dir, "")
		if err != nil {
			return err
		}
		collections := store.LoadSavedRequests().Collections
		for _, c := range collections {
			if c.ID == "" {
				if len(collections) > 1 {
					first(titleOf(c, parsed) + ": ")
				} else {
					first("")
				}
				continue
			}
			spec, err := runner.LoadSpec(store, c)
			if err != nil {
				return fmt.Errorf("collection %s: %w", request.Printable(c.Name), err)
			}
			if spec != nil {
				check(c.Name+": ", spec)
			}
		}
	} else {
		first("")
	}
	if problems > 0 {
		fmt.Fprintf(stderr, "%d problems\n", problems)
		return errReported
	}
	fmt.Fprintf(stdout, "No problems in %d operations\n", operations)
	return nil
}

// titleOf names a collection, after its spec if it was never renamed.
func titleOf(c storage.Collection, spec *openapi.ParsedSpec) string {
	if c.Name == "" && spec != nil {
		return runner.SpecTitle(spec)
	}
	return c.Name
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
	saved := store.LoadSavedRequests()
	collections := map[string]*storage.Collection{}
	specs := map[string]*openapi.ParsedSpec{}
	order := map[string]int{}
	for i := range saved.Collections {
		c := &saved.Collections[i]
		collections[c.ID], order[c.ID] = c, i
		if c.ID == "" {
			c.Name = titleOf(*c, parsed)
			specs[""] = parsed
			continue
		}
		if specs[c.ID], err = runner.LoadSpec(store, *c); err != nil {
			return fmt.Errorf("collection %s: %w", request.Printable(c.Name), err)
		}
	}
	requests := slices.DeleteFunc(saved.Requests, func(r storage.SavedRequest) bool {
		text := r.Tag + "\n" + r.Name + "\n" + r.Method + " " + r.Path
		if c := collections[r.CollectionID]; c != nil {
			text += "\n" + c.Name
		}
		return !strings.Contains(strings.ToLower(text), filter)
	})
	slices.SortStableFunc(requests, func(a, b storage.SavedRequest) int {
		return cmp.Compare(order[a.CollectionID], order[b.CollectionID])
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
	_, bail := flags["--bail"]
	failed, done := 0, 0
	heading := ""
	for _, saved := range requests {
		if ctx.Err() != nil || (bail && failed > 0) {
			break
		}
		collection := collections[saved.CollectionID]
		if collection == nil {
			collection = &storage.Collection{}
		}
		spec, serverOf := parsed.Spec, collections[""]
		if own := specs[saved.CollectionID]; own != nil {
			spec, serverOf = own.Spec, collection
		}
		req := runner.FromSaved(saved.Name, saved.ManualRequestState, spec, serverOf, runner.Credentials(store, saved.CollectionID))
		req.Collection = collection
		req.Global = runner.GlobalOf(parsed.Spec, collections[""], runner.Credentials(store, ""))
		if collection.Name != "" && heading != collection.Name && len(collections) > 1 {
			heading = collection.Name
			fmt.Fprintf(stdout, "\n%s\n", request.Printable(req.Collection.Name))
		}
		result := runner.Run(ctx, client, env, req)
		// As runner.StoreVariables does in the app, but only in memory.
		c := req.Collection
		if c.Variables == nil {
			c.Variables = map[string]string{}
		}
		for key, value := range result.Set {
			if _, own := c.Variables[key]; own || (env.Name == "" && len(collections) > 1) {
				c.Variables[key] = value
			} else {
				vars[key] = value
			}
		}
		for _, key := range result.Unset {
			delete(c.Variables, key)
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
