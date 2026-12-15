package storage

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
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
	return loadJSON(path, defaultSavedRequestsStore())
}

func (s *Store) SaveSavedRequests(store SavedRequestsStore) error {
	return atomicWriteJSON(s.savedRequestsPath(), store)
}

func (s *Store) AddSavedRequest(req SavedRequest) (SavedRequest, error) {
	store := s.LoadSavedRequests()
	now := time.Now().UTC().Format(time.RFC3339)
	req.ID = uuid.NewString()
	req.CreatedAt = now
	req.UpdatedAt = now
	store.Requests = append(store.Requests, req)
	if err := s.SaveSavedRequests(store); err != nil {
		return SavedRequest{}, err
	}
	return req, nil
}

func (s *Store) UpdateSavedRequest(id string, updates func(*SavedRequest)) (*SavedRequest, error) {
	store := s.LoadSavedRequests()
	for i := range store.Requests {
		if store.Requests[i].ID == id {
			updates(&store.Requests[i])
			store.Requests[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			if err := s.SaveSavedRequests(store); err != nil {
				return nil, err
			}
			return &store.Requests[i], nil
		}
	}
	return nil, nil
}

func (s *Store) DeleteSavedRequest(id string) (bool, error) {
	store := s.LoadSavedRequests()
	initialLen := len(store.Requests)
	filtered := store.Requests[:0]
	for _, r := range store.Requests {
		if r.ID != id {
			filtered = append(filtered, r)
		}
	}
	store.Requests = filtered
	if len(store.Requests) == initialLen {
		return false, nil
	}
	return true, s.SaveSavedRequests(store)
}

func (s *Store) AddCustomTag(tag CustomTag) error {
	store := s.LoadSavedRequests()
	for _, t := range store.CustomTags {
		if t.Name == tag.Name {
			return nil
		}
	}
	store.CustomTags = append(store.CustomTags, tag)
	return s.SaveSavedRequests(store)
}

// RenameCustomTag renames a custom tag and every saved request tagged with
// it, matching useSavedRequests.ts's renameTag: refuses empty/unchanged
// names and names already in use by another tag or request.
func (s *Store) RenameCustomTag(oldName, newName string) (bool, error) {
	if newName == "" || oldName == newName {
		return false, nil
	}
	store := s.LoadSavedRequests()
	for _, t := range store.CustomTags {
		if t.Name == newName {
			return false, nil
		}
	}
	for _, r := range store.Requests {
		if r.Tag == newName {
			return false, nil
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for i := range store.CustomTags {
		if store.CustomTags[i].Name == oldName {
			store.CustomTags[i].Name = newName
		}
	}
	for i := range store.Requests {
		if store.Requests[i].Tag == oldName {
			store.Requests[i].Tag = newName
			store.Requests[i].UpdatedAt = now
		}
	}
	return true, s.SaveSavedRequests(store)
}

func (s *Store) DeleteCustomTag(tagName string) (bool, error) {
	store := s.LoadSavedRequests()
	initialLen := len(store.CustomTags)
	filtered := store.CustomTags[:0]
	for _, t := range store.CustomTags {
		if t.Name != tagName {
			filtered = append(filtered, t)
		}
	}
	store.CustomTags = filtered
	if len(store.CustomTags) == initialLen {
		return false, nil
	}
	return true, s.SaveSavedRequests(store)
}

// ============ Overrides ============

// GetEndpointID builds the key overrides are stored under, e.g. "GET /pet/{petId}".
func GetEndpointID(method, path string) string {
	return strings.ToUpper(method) + " " + path
}

func (s *Store) LoadOverrides() OverridesStore {
	return loadJSON(s.overridesPath(), defaultOverridesStore())
}

func (s *Store) SaveOverridesStore(store OverridesStore) error {
	return atomicWriteJSON(s.overridesPath(), store)
}

func (s *Store) GetEndpointOverride(method, path string) *EndpointOverride {
	store := s.LoadOverrides()
	if o, ok := store.Endpoints[GetEndpointID(method, path)]; ok {
		return &o
	}
	return nil
}

func (s *Store) SaveEndpointOverride(method, path string, override EndpointOverride) error {
	store := s.LoadOverrides()
	override.LastUsed = time.Now().UTC().Format(time.RFC3339)
	store.Endpoints[GetEndpointID(method, path)] = override
	return s.SaveOverridesStore(store)
}

func (s *Store) DeleteEndpointOverride(method, path string) (bool, error) {
	store := s.LoadOverrides()
	id := GetEndpointID(method, path)
	if _, ok := store.Endpoints[id]; !ok {
		return false, nil
	}
	delete(store.Endpoints, id)
	return true, s.SaveOverridesStore(store)
}

// ============ Auth ============

func (s *Store) LoadAuth() AuthStore {
	return loadJSON(s.authPath(), defaultAuthStore())
}

func (s *Store) SaveAuth(store AuthStore) error {
	return atomicWriteJSON(s.authPath(), store)
}

// SetCredential stores one scheme's credential value, matching
// useAuth.ts's setCredential.
func (s *Store) SetCredential(schemeName, value string) error {
	store := s.LoadAuth()
	if store.Credentials == nil {
		store.Credentials = map[string]string{}
	}
	store.Credentials[schemeName] = value
	return s.SaveAuth(store)
}

// SetOAuthClient stores the client configuration of an OAuth scheme.
func (s *Store) SetOAuthClient(schemeName string, client OAuthClient) error {
	store := s.LoadAuth()
	if store.OAuth == nil {
		store.OAuth = map[string]OAuthClient{}
	}
	store.OAuth[schemeName] = client
	return s.SaveAuth(store)
}

// ============ Environments ============

func (s *Store) LoadEnvironments() EnvironmentsStore {
	return loadJSON(s.environmentsPath(), defaultEnvironmentsStore())
}

func (s *Store) SaveEnvironments(store EnvironmentsStore) error {
	return atomicWriteJSON(s.environmentsPath(), store)
}

// SetActiveEnvironment matches useEnvironments.ts's setActive.
func (s *Store) SetActiveEnvironment(index int) error {
	store := s.LoadEnvironments()
	store.ActiveIndex = index
	return s.SaveEnvironments(store)
}

// AddEnvironment appends a new, variable-less environment, matching
// useEnvironments.ts's addEnvironment.
func (s *Store) AddEnvironment(name string) error {
	store := s.LoadEnvironments()
	store.Environments = append(store.Environments, Environment{Name: name, Variables: map[string]string{}})
	return s.SaveEnvironments(store)
}

// DeleteEnvironment removes the environment at index and re-clamps
// ActiveIndex, matching useEnvironments.ts's deleteEnvironment.
func (s *Store) DeleteEnvironment(index int) error {
	store := s.LoadEnvironments()
	if index < 0 || index >= len(store.Environments) {
		return nil
	}
	store.Environments = append(store.Environments[:index], store.Environments[index+1:]...)
	if store.ActiveIndex >= len(store.Environments) {
		store.ActiveIndex = len(store.Environments) - 1
	}
	return s.SaveEnvironments(store)
}

// SetEnvironmentVariable matches useEnvironments.ts's setVariable.
func (s *Store) SetEnvironmentVariable(envIndex int, key, value string) error {
	store := s.LoadEnvironments()
	if envIndex < 0 || envIndex >= len(store.Environments) {
		return nil
	}
	if store.Environments[envIndex].Variables == nil {
		store.Environments[envIndex].Variables = map[string]string{}
	}
	store.Environments[envIndex].Variables[key] = value
	return s.SaveEnvironments(store)
}

// DeleteEnvironmentVariable matches useEnvironments.ts's deleteVariable.
func (s *Store) DeleteEnvironmentVariable(envIndex int, key string) error {
	store := s.LoadEnvironments()
	if envIndex < 0 || envIndex >= len(store.Environments) {
		return nil
	}
	delete(store.Environments[envIndex].Variables, key)
	return s.SaveEnvironments(store)
}

// UpdateEnvironment sets and removes variables of the named environment,
// reporting whether it exists.
func (s *Store) UpdateEnvironment(name string, set map[string]string, unset []string) (bool, error) {
	store := s.LoadEnvironments()
	for i := range store.Environments {
		env := &store.Environments[i]
		if env.Name != name {
			continue
		}
		if env.Variables == nil {
			env.Variables = map[string]string{}
		}
		maps.Copy(env.Variables, set)
		for _, key := range unset {
			delete(env.Variables, key)
		}
		return true, s.SaveEnvironments(store)
	}
	return false, nil
}

// ============ History ============

func (s *Store) LoadHistory() HistoryStore {
	return loadJSON(s.scopedPath(historyFile), HistoryStore{Version: "1.0"})
}

func (s *Store) SaveHistory(store HistoryStore) error {
	return atomicWriteJSON(s.scopedPath(historyFile), store)
}

// AddHistory records an executed request, dropping the oldest ones.
func (s *Store) AddHistory(entry HistoryEntry) error {
	store := s.LoadHistory()
	entry.Time = time.Now().UTC().Format(time.RFC3339)
	store.Entries = append([]HistoryEntry{entry}, store.Entries...)
	store.Entries = store.Entries[:min(len(store.Entries), maxHistory)]
	return s.SaveHistory(store)
}

// ============ Settings ============

func (s *Store) LoadSettings() Settings {
	return loadJSON(s.scopedPath(settingsFile), Settings{})
}

func (s *Store) SaveSettings(settings Settings) error {
	return atomicWriteJSON(s.scopedPath(settingsFile), settings)
}
