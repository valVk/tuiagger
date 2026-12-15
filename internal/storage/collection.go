package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var internalFiles = map[string]bool{
	authFile:          true,
	overridesFile:     true,
	savedRequestsFile: true,
	environmentsFile:  true,
	historyFile:       true,
	settingsFile:      true,
	collectionFile:    true,
}

type CollectionConfig struct {
	Name string
	// Source is "" if the project has no spec in its directory itself, as
	// after deleting the first one.
	Source string
	Path   string
	// Origin is the URL or file an imported collection's spec came from.
	// Source is then the local copy.
	Origin string
}

// collectionInfo is the content of collection.json.
type collectionInfo struct {
	Source string `json:"source"`
}

// BaseDir is ~/.tuiagger, where named collections live.
func BaseDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, storageDirName), nil
}

// ResolveCollection maps a CLI argument to a spec source, matching
// collectionResolver.ts's resolveCollection: URLs and anything that looks
// like a path (contains a separator or a spec extension) are used directly;
// anything else is looked up as a named collection under ~/.tuiagger. A nil
// result (no error) means "not found" — mirrors the TS function returning
// null rather than throwing.
func ResolveCollection(nameOrPath string) (*CollectionConfig, error) {
	if strings.HasPrefix(nameOrPath, "http://") || strings.HasPrefix(nameOrPath, "https://") {
		return &CollectionConfig{Name: "Remote", Source: nameOrPath, Path: nameOrPath}, nil
	}

	if strings.ContainsAny(nameOrPath, "/\\") ||
		strings.HasSuffix(nameOrPath, ".json") ||
		strings.HasSuffix(nameOrPath, ".yaml") ||
		strings.HasSuffix(nameOrPath, ".yml") {
		return &CollectionConfig{Name: "Local", Source: nameOrPath, Path: nameOrPath}, nil
	}

	base, err := BaseDir()
	if err != nil {
		return nil, err
	}
	collectionDir := filepath.Join(base, nameOrPath)

	if _, err := os.Stat(collectionDir); err != nil {
		return nil, nil
	}

	source := findSpecFile(collectionDir)
	if source != "" {
		source = filepath.Join(collectionDir, source)
	} else if _, err := os.Stat(filepath.Join(collectionDir, savedRequestsFile)); err != nil {
		return nil, nil
	}

	return &CollectionConfig{
		Name:   nameOrPath,
		Source: source,
		Path:   collectionDir,
		Origin: loadJSON(filepath.Join(collectionDir, collectionFile), collectionInfo{}).Source,
	}, nil
}

// findSpecFile names the spec in a collection directory, or "".
func findSpecFile(dir string) string {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		isSpecExt := strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
		if isSpecExt && !internalFiles[name] {
			return name
		}
	}
	return ""
}

// ErrCollectionExists is returned when creating a collection would replace
// the spec of an existing one.
var ErrCollectionExists = errors.New("collection already exists")

// CreateCollection stores spec as the collection called name. origin is
// where it came from, if it can be fetched again. With replace, an existing
// spec is kept next to the new one as *.bak; auth, environments and saved
// requests are never touched.
func CreateCollection(name string, spec []byte, origin string, replace bool) (*CollectionConfig, error) {
	if err := validateCollectionName(name); err != nil {
		return nil, err
	}
	base, err := BaseDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(base, name)
	unlock, err := lockDir(dir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if old := findSpecFile(dir); old != "" {
		if !replace {
			return nil, ErrCollectionExists
		}
		if err := os.Rename(filepath.Join(dir, old), filepath.Join(dir, old+".bak")); err != nil {
			return nil, err
		}
	}
	file := "openapi.yaml"
	if strings.HasPrefix(strings.TrimSpace(string(spec)), "{") {
		file = "openapi.json"
	}
	if err := atomicWrite(filepath.Join(dir, file), spec); err != nil {
		return nil, err
	}
	info := filepath.Join(dir, collectionFile)
	if origin == "" {
		if err := os.Remove(info); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	} else if err := atomicWriteJSON(info, collectionInfo{Source: origin}); err != nil {
		return nil, err
	}
	return ResolveCollection(name)
}

// SaveSpec atomically replaces a collection's local copy of its spec.
func SaveSpec(path string, spec []byte) error {
	unlock, err := lockDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer unlock()
	return atomicWrite(path, spec)
}

// validateCollectionName accepts only names ResolveCollection would look up
// as a collection rather than open as a path.
func validateCollectionName(name string) error {
	switch {
	case name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "-"):
	case strings.ContainsAny(name, "/\\:"):
	case slices.Contains([]string{".json", ".yaml", ".yml"}, filepath.Ext(name)):
	default:
		return nil
	}
	return fmt.Errorf("invalid collection name %q: use a plain name such as MyAPI", name)
}

// ListCollections lists subdirectories of ~/.tuiagger.
func ListCollections() ([]string, error) {
	base, err := BaseDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return []string{}, nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}
