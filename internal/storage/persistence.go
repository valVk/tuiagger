package storage

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	storageDirName    = ".tuiagger"
	savedRequestsFile = "saved-requests.json"
	overridesFile     = "overrides.json"
	authFile          = "auth.json"
	environmentsFile  = "environments.json"
	historyFile       = "history.json"
	settingsFile      = "settings.json"
	collectionFile    = "collection.json"
)

// maxHistory is how many executed requests are remembered.
const maxHistory = 100

// Store resolves the on-disk paths for one running instance of tuiagger.
// collectionDir is the directory holding a named collection's spec (e.g.
// ~/.tuiagger/PetStore); it's empty when the spec was loaded from a bare
// local file path or a URL. This replaces the TS version's package-level
// mutable currentCollectionPath with an explicit value threaded by the
// caller — same behavior, no global state to reset between tests.
type Store struct {
	collectionDir string
	cwd           string
}

// NewStore builds a Store rooted at cwd, optionally scoped to a collection
// directory. Passing "" for cwd resolves the real working directory.
func NewStore(collectionDir, cwd string) (*Store, error) {
	if cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		cwd = wd
	}
	s := &Store{collectionDir: collectionDir, cwd: cwd}
	// Files written by earlier versions were world-readable.
	for _, path := range []string{s.savedRequestsPath(), s.overridesPath(), s.authPath(), s.environmentsPath(), s.scopedPath(historyFile), s.scopedPath(settingsFile)} {
		if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 {
			_ = os.Chmod(path, 0o600)
		}
	}
	return s, nil
}

func (s *Store) savedRequestsPath() string { return s.scopedPath(savedRequestsFile) }

// legacySavedRequestsPath is where earlier versions kept a collection's
// saved requests: in the working directory, shared by all collections.
func (s *Store) legacySavedRequestsPath() string {
	return filepath.Join(s.cwd, storageDirName, savedRequestsFile)
}

func (s *Store) scopedPath(filename string) string {
	if s.collectionDir != "" {
		return filepath.Join(s.collectionDir, filename)
	}
	return filepath.Join(s.cwd, storageDirName, filename)
}

func (s *Store) overridesPath() string    { return s.scopedPath(overridesFile) }
func (s *Store) authPath() string         { return s.scopedPath(authFile) }
func (s *Store) environmentsPath() string { return s.scopedPath(environmentsFile) }

// atomicWriteJSON writes data to path via a tmp-file-then-rename so a crash
// mid-write can never leave a truncated/corrupt store on disk. Every store
// may hold secrets (tokens in auth, environments or plain headers), so all
// of them are readable by the owner only.
func atomicWriteJSON(path string, data any) error {
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, encoded)
}

func atomicWrite(path string, encoded []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	// WriteFile keeps the mode of a file left over from a crash.
	_ = os.Remove(tmpPath)
	if err := os.WriteFile(tmpPath, encoded, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// loadJSON reads and decodes path into a T, returning fallback for any
// error (missing file, unreadable, malformed JSON) — matching the TS
// load*'s blanket try/catch.
func loadJSON[T any](path string, fallback T) T {
	data, err := os.ReadFile(path)
	if err != nil {
		return fallback
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return fallback
	}
	return v
}

// ============ Saved Requests ============

func (s *Store) LoadSavedRequests() SavedRequestsStore {
	path := s.savedRequestsPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		path = s.legacySavedRequestsPath()
	}
	store := loadJSON(path, defaultSavedRequestsStore())
	s.listSpecFile(&store)
	// A request saved while another tuiagger deleted its collection.
	for i := range store.Requests {
		r := &store.Requests[i]
		if r.CollectionID != "" && store.collection(r.CollectionID) == nil {
			r.CollectionID, r.Tag = "", cmp.Or(r.Tag, "default")
		}
	}
	// Names stored with their braces never matched anything.
	for _, c := range store.Collections {
		for key, value := range maps.Clone(c.Variables) {
			if name := VariableName(key); name != key {
				delete(c.Variables, key)
				if _, ok := c.Variables[name]; !ok && name != "" {
					c.Variables[name] = value
				}
			}
		}
	}
	return store
}

func (s *Store) updateSavedRequests(change func(*SavedRequestsStore) bool) error {
	return update(s.savedRequestsPath(), s.LoadSavedRequests, change)
}

func (s *Store) AddSavedRequest(req SavedRequest) (SavedRequest, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	req.ID = uuid.NewString()
	req.CreatedAt = now
	req.UpdatedAt = now
	err := s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		store.Requests = append(store.Requests, req)
		return true
	})
	if err != nil {
		return SavedRequest{}, err
	}
	return req, nil
}

// UpdateSavedRequest returns the changed request, or nil if there is none
// with that id.
func (s *Store) UpdateSavedRequest(id string, updates func(*SavedRequest)) (*SavedRequest, error) {
	var updated *SavedRequest
	err := s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		i := slices.IndexFunc(store.Requests, func(r SavedRequest) bool { return r.ID == id })
		if i < 0 {
			return false
		}
		updated = &store.Requests[i]
		updates(updated)
		updated.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		return true
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Store) DeleteSavedRequest(id string) (bool, error) {
	deleted := false
	err := s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		before := len(store.Requests)
		store.Requests = slices.DeleteFunc(store.Requests, func(r SavedRequest) bool { return r.ID == id })
		deleted = len(store.Requests) < before
		return deleted
	})
	return deleted && err == nil, err
}

func (s *Store) AddCustomTag(tag CustomTag) error {
	return s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		if slices.ContainsFunc(store.CustomTags, func(t CustomTag) bool {
			return t.Name == tag.Name && t.CollectionID == tag.CollectionID
		}) {
			return false
		}
		store.CustomTags = append(store.CustomTags, tag)
		return true
	})
}

// RenameCustomTag renames a custom tag and every saved request tagged with
// it, matching useSavedRequests.ts's renameTag: refuses empty/unchanged
// names and names already in use by another tag or request. collectionID is
// "" or the collection the tag is a folder of.
func (s *Store) RenameCustomTag(collectionID, oldName, newName string) (bool, error) {
	if newName == "" || oldName == newName {
		return false, nil
	}
	renamed := false
	err := s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		if slices.ContainsFunc(store.CustomTags, func(t CustomTag) bool { return t.CollectionID == collectionID && t.Name == newName }) ||
			slices.ContainsFunc(store.Requests, func(r SavedRequest) bool { return r.CollectionID == collectionID && r.Tag == newName }) {
			return false
		}
		now := time.Now().UTC().Format(time.RFC3339)
		for i := range store.CustomTags {
			if store.CustomTags[i].CollectionID == collectionID && store.CustomTags[i].Name == oldName {
				store.CustomTags[i].Name = newName
			}
		}
		for i := range store.Requests {
			if store.Requests[i].CollectionID == collectionID && store.Requests[i].Tag == oldName {
				store.Requests[i].Tag = newName
				store.Requests[i].UpdatedAt = now
			}
		}
		renamed = true
		return true
	})
	return renamed && err == nil, err
}

// DeleteCustomTag removes a tag. Requests in a collection's folder move out
// of it.
func (s *Store) DeleteCustomTag(collectionID, tagName string) (bool, error) {
	deleted := false
	err := s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		before := len(store.CustomTags)
		store.CustomTags = slices.DeleteFunc(store.CustomTags, func(t CustomTag) bool { return t.CollectionID == collectionID && t.Name == tagName })
		deleted = len(store.CustomTags) < before
		for i := range store.Requests {
			if r := &store.Requests[i]; collectionID != "" && r.CollectionID == collectionID && r.Tag == tagName {
				r.Tag, deleted = "", true
			}
		}
		return deleted
	})
	return deleted && err == nil, err
}

// ============ Overrides ============

// GetEndpointID builds the key overrides are stored under, e.g. "GET /pet/{petId}".
func GetEndpointID(method, path string) string {
	return strings.ToUpper(method) + " " + path
}

func (s *Store) LoadOverrides() OverridesStore {
	return loadJSON(s.overridesPath(), defaultOverridesStore())
}

func (s *Store) GetEndpointOverride(method, path string) *EndpointOverride {
	store := s.LoadOverrides()
	if o, ok := store.Endpoints[GetEndpointID(method, path)]; ok {
		return &o
	}
	return nil
}

// UpdateEndpointOverride applies change to an endpoint's override, which is
// empty if there was none, and removes it if change returns false.
func (s *Store) UpdateEndpointOverride(method, path string, change func(*EndpointOverride) bool) error {
	return update(s.overridesPath(), s.LoadOverrides, func(store *OverridesStore) bool {
		id := GetEndpointID(method, path)
		override, existed := store.Endpoints[id]
		if !change(&override) {
			delete(store.Endpoints, id)
			return existed
		}
		override.LastUsed = time.Now().UTC().Format(time.RFC3339)
		if store.Endpoints == nil {
			store.Endpoints = map[string]EndpointOverride{}
		}
		store.Endpoints[id] = override
		return true
	})
}

func (s *Store) SaveEndpointOverride(method, path string, override EndpointOverride) error {
	return s.UpdateEndpointOverride(method, path, func(o *EndpointOverride) bool {
		*o = override
		return true
	})
}

func (s *Store) DeleteEndpointOverride(method, path string) (bool, error) {
	deleted := false
	err := update(s.overridesPath(), s.LoadOverrides, func(store *OverridesStore) bool {
		id := GetEndpointID(method, path)
		_, deleted = store.Endpoints[id]
		delete(store.Endpoints, id)
		return deleted
	})
	return deleted && err == nil, err
}

// ============ Auth ============

func (s *Store) LoadAuth() AuthStore {
	return loadJSON(s.authPath(), defaultAuthStore())
}

func (s *Store) updateAuth(change func(*AuthStore)) error {
	return update(s.authPath(), s.LoadAuth, func(store *AuthStore) bool {
		change(store)
		return true
	})
}

// SetCredential stores one scheme's credential value, matching
// useAuth.ts's setCredential. An empty value removes it.
func (s *Store) SetCredential(schemeName, value string) error {
	return s.updateAuth(func(store *AuthStore) {
		if value == "" {
			delete(store.Credentials, schemeName)
			return
		}
		if store.Credentials == nil {
			store.Credentials = map[string]string{}
		}
		store.Credentials[schemeName] = value
	})
}

// SetOAuthClient stores the client configuration of an OAuth scheme.
func (s *Store) SetOAuthClient(schemeName string, client OAuthClient) error {
	return s.updateAuth(func(store *AuthStore) {
		if store.OAuth == nil {
			store.OAuth = map[string]OAuthClient{}
		}
		store.OAuth[schemeName] = client
	})
}

// ============ Environments ============

// Environments are changed by name: another tuiagger may have moved them to
// a different position since they were shown.

// LoadEnvironments returns the environments with unique names: files written
// by earlier versions may hold several of the same one.
func (s *Store) LoadEnvironments() EnvironmentsStore {
	store := loadJSON(s.environmentsPath(), defaultEnvironmentsStore())
	for i := range store.Environments {
		name := store.Environments[i].Name
		for n := 2; store.index(store.Environments[i].Name) < i; n++ {
			store.Environments[i].Name = fmt.Sprintf("%s (%d)", name, n)
		}
	}
	return store
}

// index returns the position of the environment called name, or -1.
func (e EnvironmentsStore) index(name string) int {
	return slices.IndexFunc(e.Environments, func(env Environment) bool { return env.Name == name })
}

// updateEnvironment applies change to the environment at the position of
// name, failing if it no longer exists.
func (s *Store) updateEnvironment(name string, change func(store *EnvironmentsStore, i int)) error {
	found := false
	err := update(s.environmentsPath(), s.LoadEnvironments, func(store *EnvironmentsStore) bool {
		i := store.index(name)
		if found = i >= 0; found {
			change(store, i)
		}
		return found
	})
	if err == nil && !found {
		return fmt.Errorf("environment %q %w", name, ErrNotFound)
	}
	return err
}

// ErrNotFound is returned when changing an environment that doesn't exist.
var ErrNotFound = errors.New("no longer exists")

// SetActiveEnvironment makes the named environment the active one.
func (s *Store) SetActiveEnvironment(name string) error {
	return s.updateEnvironment(name, func(store *EnvironmentsStore, i int) { store.ActiveIndex = i })
}

// AddEnvironment appends a new, variable-less environment.
func (s *Store) AddEnvironment(name string) error {
	exists := false
	err := update(s.environmentsPath(), s.LoadEnvironments, func(store *EnvironmentsStore) bool {
		if exists = store.index(name) >= 0; exists {
			return false
		}
		store.Environments = append(store.Environments, Environment{Name: name, Variables: map[string]string{}})
		return true
	})
	if err == nil && exists {
		return fmt.Errorf("environment %q already exists", name)
	}
	return err
}

// MergeEnvironment adds env, or its variables to the environment of that
// name. It becomes active if no other one is.
func (s *Store) MergeEnvironment(env Environment) error {
	return update(s.environmentsPath(), s.LoadEnvironments, func(store *EnvironmentsStore) bool {
		i := store.index(env.Name)
		if i < 0 {
			i = len(store.Environments)
			store.Environments = append(store.Environments, Environment{Name: env.Name})
		}
		store.Environments[i].set(env.Variables)
		if store.ActiveIndex < 0 || store.ActiveIndex >= len(store.Environments) {
			store.ActiveIndex = i
		}
		return true
	})
}

// DeleteEnvironment removes the named environment. If it was the active
// one, its neighbor becomes active.
func (s *Store) DeleteEnvironment(name string) error {
	return s.updateEnvironment(name, func(store *EnvironmentsStore, i int) {
		store.Environments = slices.Delete(store.Environments, i, i+1)
		if i < store.ActiveIndex || store.ActiveIndex >= len(store.Environments) {
			store.ActiveIndex--
		}
	})
}

func (s *Store) SetEnvironmentVariable(env, key, value string) error {
	return s.UpdateEnvironment(env, map[string]string{key: value}, nil)
}

func (s *Store) DeleteEnvironmentVariable(env, key string) error {
	return s.UpdateEnvironment(env, nil, []string{key})
}

// UpdateEnvironment sets and removes variables of the named environment.
func (s *Store) UpdateEnvironment(name string, set map[string]string, unset []string) error {
	return s.updateEnvironment(name, func(store *EnvironmentsStore, i int) {
		store.Environments[i].set(set)
		for _, key := range unset {
			delete(store.Environments[i].Variables, key)
		}
	})
}

func (e *Environment) set(variables map[string]string) {
	if e.Variables == nil {
		e.Variables = map[string]string{}
	}
	maps.Copy(e.Variables, variables)
}

// ============ History ============

func (s *Store) LoadHistory() HistoryStore {
	return loadJSON(s.scopedPath(historyFile), HistoryStore{Version: "1.0"})
}

func (s *Store) updateHistory(change func(*HistoryStore) bool) error {
	return update(s.scopedPath(historyFile), s.LoadHistory, change)
}

// AddHistory records an executed request, dropping the oldest ones.
func (s *Store) AddHistory(entry HistoryEntry) error {
	entry.Time = time.Now().UTC().Format(time.RFC3339)
	return s.updateHistory(func(store *HistoryStore) bool {
		store.Entries = append([]HistoryEntry{entry}, store.Entries...)
		store.Entries = store.Entries[:min(len(store.Entries), maxHistory)]
		return true
	})
}

// RemoveHistory removes an entry returned by LoadHistory.
func (s *Store) RemoveHistory(entry HistoryEntry) error {
	return s.updateHistory(func(store *HistoryStore) bool {
		i := slices.IndexFunc(store.Entries, func(e HistoryEntry) bool { return reflect.DeepEqual(e, entry) })
		if i < 0 {
			return false
		}
		store.Entries = slices.Delete(store.Entries, i, i+1)
		return true
	})
}

// ============ Settings ============

func (s *Store) LoadSettings() Settings {
	return loadJSON(s.scopedPath(settingsFile), Settings{})
}

// UpdateSettings stores the fields that differ between before and after,
// leaving alone what another tuiagger changed, and returns the result.
func (s *Store) UpdateSettings(before, after Settings) (Settings, error) {
	merged := after
	err := update(s.scopedPath(settingsFile), s.LoadSettings, func(stored *Settings) bool {
		was, is, target := reflect.ValueOf(before), reflect.ValueOf(after), reflect.ValueOf(stored).Elem()
		for i := range is.NumField() {
			if !was.Field(i).Equal(is.Field(i)) {
				target.Field(i).Set(is.Field(i))
			}
		}
		merged = *stored
		return true
	})
	if err != nil {
		return after, err
	}
	return merged, nil
}
