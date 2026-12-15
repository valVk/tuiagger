// Command tuiagger is a terminal UI for browsing and exercising OpenAPI specs.
package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/storage"
	"github.com/valVK/tuiagger/internal/tui"
)

// version is set at build time via -ldflags "-X main.version=vX.Y.Z"
// (see .github/workflows/release.yml). Defaults to "dev" for local builds.
var version = "dev"

const helpText = `
tuiagger - TUI Swagger/OpenAPI Documentation Viewer

Usage:
  tuiagger <collection>           Load from ~/.tuiagger/<collection>/
  tuiagger <spec-path-or-url>     Load from file path or URL

  tuiagger import <name> <file-or-url>... [--force]
      Save a spec as a project; Ctrl+r then updates it from there. More specs
      are added to the project as collections, now or later.
  tuiagger init <name>            Create an empty collection
  tuiagger run <collection> [filter] [--env <name>] [--bail]
      Run the saved requests whose name, tag or path contains filter.
      Exits with 1 if a request or one of its tests fails.
  tuiagger validate <collection-or-spec>
      List problems in a spec

Examples:
  tuiagger PetStore
  tuiagger ./openapi.json
  tuiagger https://petstore3.swagger.io/api/v3/openapi.json
  tuiagger import PetStore https://petstore3.swagger.io/api/v3/openapi.json

Options:
  --help, -h     Show this help message
  --version, -v  Show version number
  --list, -l     List available collections
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run contains all argument handling and exits nowhere itself, so it's
// testable without spawning a subprocess.
func run(args []string, stdout, stderr io.Writer) int {
	if hasFlag(args, "--help", "-h") {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	if hasFlag(args, "--version", "-v") {
		fmt.Fprintln(stdout, "tuiagger", version)
		return 0
	}
	if hasFlag(args, "--list", "-l") {
		printCollections(stdout)
		return 0
	}

	if len(args) == 0 || args[0] == "" {
		fmt.Fprintln(stderr, "Error: Please provide a collection name, path, or URL")
		fmt.Fprint(stderr, helpText)
		return 1
	}

	if command, ok := commands[args[0]]; ok && !isCollection(args) {
		if err := command(args[1:], stdout, stderr); err != nil {
			if !errors.Is(err, errReported) {
				fmt.Fprintf(stderr, "Error: %v\n", err)
			}
			return 1
		}
		return 0
	}

	collection, parsed, ok := loadCollection(args[0], stderr)
	if !ok {
		return 1
	}

	// "Remote"/"Local" are ResolveCollection's placeholder names for a bare
	// URL or file path — not a real collection name worth showing in the UI,
	// and per collectionResolver.ts's setCollectionPath, only a real named
	// collection scopes override/auth/environment storage to its directory.
	displayName := collection.Name
	if collectionDir(collection) == "" {
		displayName = ""
	}

	store, err := storage.NewStore(collectionDir(collection), "")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}

	if collection.Source == "" {
		parsed = nil // a stand-in
	}
	model := tui.New(parsed, displayName).
		WithServices(request.ClientFor(store.LoadSettings()), store).
		WithSource(collection.Source)
	if err := launchTUI(model); err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

// loadCollection resolves and parses a collection, path or URL, reporting
// failures to stderr.
func loadCollection(input string, stderr io.Writer) (*storage.CollectionConfig, *openapi.ParsedSpec, bool) {
	collection, err := storage.ResolveCollection(input)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return nil, nil, false
	}
	if collection == nil {
		fmt.Fprintf(stderr, "Error: Collection %q not found in ~/.tuiagger/\n\n", input)
		fmt.Fprintln(stderr, "Make sure the directory exists and contains an OpenAPI spec file (JSON/YAML).")
		printCollections(stderr)
		return nil, nil, false
	}
	parsed, err := parseCollection(collection)
	if err != nil {
		fmt.Fprintf(stderr, "Error loading spec: %v\n", err)
		return nil, nil, false
	}
	return collection, parsed, true
}

// parseCollection reads the local copy of an imported spec, but resolves
// relative servers and $refs against where it came from.
func parseCollection(collection *storage.CollectionConfig) (*openapi.ParsedSpec, error) {
	if collection.Source == "" {
		return openapi.Empty(collection.Name), nil
	}
	data, err := openapi.Load(collection.Source)
	if err != nil {
		return nil, err
	}
	return openapi.Parse(data, cmp.Or(collection.Origin, collection.Source))
}

// collectionDir is where a named collection keeps its data, "" for a bare
// path or URL.
func collectionDir(collection *storage.CollectionConfig) string {
	if collection.Name == "Remote" || collection.Name == "Local" {
		return ""
	}
	return collection.Path
}

// launchTUI runs the real Bubbletea program. It's a package-level var so
// tests can swap in a stub instead of taking over the terminal.
var launchTUI = func(model tui.Model) error {
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func hasFlag(args []string, names ...string) bool {
	for _, a := range args {
		if slices.Contains(names, a) {
			return true
		}
	}
	return false
}

func printCollections(w io.Writer) {
	collections, err := storage.ListCollections()
	if err != nil || len(collections) == 0 {
		fmt.Fprintln(w, "No collections found in ~/.tuiagger/")
		fmt.Fprintln(w, "\nTo create a collection:")
		fmt.Fprintln(w, "  tuiagger import MyAPI <file-or-url>")
		return
	}
	fmt.Fprintln(w, "Available collections:")
	fmt.Fprintln(w)
	for _, name := range collections {
		fmt.Fprintln(w, " ", name)
	}
}
