package storage

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
)

func (s *SavedRequestsStore) collection(id string) *Collection {
	i := slices.IndexFunc(s.Collections, func(c Collection) bool { return c.ID == id })
	if i < 0 {
		return nil
	}
	return &s.Collections[i]
}

// uniqueName returns name, numbered if another collection has it already.
func (s *SavedRequestsStore) uniqueName(name string) string {
	unique := name
	for n := 2; slices.ContainsFunc(s.Collections, func(c Collection) bool { return c.Name == unique }); n++ {
		unique = fmt.Sprintf("%s (%d)", name, n)
	}
	return unique
}

// Collection returns the collection with that id, or nil.
func (s *Store) Collection(id string) *Collection {
	if s == nil || id == "" {
		return nil
	}
	store := s.LoadSavedRequests()
	return store.collection(id)
}

// AddCollection stores a new collection and returns it with its id and
// final name.
func (s *Store) AddCollection(c Collection) (Collection, error) {
	c.ID = uuid.NewString()
	err := s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		c.Name = store.uniqueName(c.Name)
		store.Collections = append(store.Collections, c)
		return true
	})
	return c, err
}

// UpdateCollection applies change to a collection, failing if it no longer
// exists. A new name is numbered if it is taken.
func (s *Store) UpdateCollection(id string, change func(*Collection)) error {
	found := false
	err := s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		c := store.collection(id)
		if found = c != nil; !found {
			return false
		}
		before := c.Name
		updated := *c
		change(&updated)
		if updated.Name != before {
			c.Name = "" // its own name is not taken
			updated.Name = store.uniqueName(updated.Name)
		}
		*c = updated
		return true
	})
	if err == nil && !found {
		return fmt.Errorf("the collection %w", ErrNotFound)
	}
	return err
}

// UpdateCollectionVariables sets and removes variables of a collection.
func (s *Store) UpdateCollectionVariables(id string, set map[string]string, unset []string) error {
	return s.UpdateCollection(id, func(c *Collection) {
		if c.Variables == nil {
			c.Variables = map[string]string{}
		}
		maps.Copy(c.Variables, set)
		for _, key := range unset {
			delete(c.Variables, key)
		}
	})
}

// DeleteCollection removes a collection with its spec, folders, requests
// and the saved parameters of its endpoints.
func (s *Store) DeleteCollection(id string) error {
	spec := ""
	err := s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		c := store.collection(id)
		if id == "" || c == nil {
			return false
		}
		spec = s.CollectionSpecPath(*c)
		store.Collections = slices.DeleteFunc(store.Collections, func(c Collection) bool { return c.ID == id })
		store.Requests = slices.DeleteFunc(store.Requests, func(r SavedRequest) bool { return r.CollectionID == id })
		store.CustomTags = slices.DeleteFunc(store.CustomTags, func(t CustomTag) bool { return t.CollectionID == id })
		return true
	})
	if err != nil || spec == "" {
		return err
	}
	if err = os.Remove(spec); err != nil && !os.IsNotExist(err) {
		return err
	}
	err = s.updateAuth(func(store *AuthStore) {
		own := func(key string) bool { return strings.HasPrefix(key, CollectionPath(id, "")) }
		maps.DeleteFunc(store.Credentials, func(key, _ string) bool { return own(key) })
		maps.DeleteFunc(store.OAuth, func(key string, _ OAuthClient) bool { return own(key) })
	})
	if err != nil {
		return err
	}
	return update(s.overridesPath(), s.LoadOverrides, func(store *OverridesStore) bool {
		before := len(store.Endpoints)
		maps.DeleteFunc(store.Endpoints, func(key string, _ EndpointOverride) bool {
			return strings.Contains(key, " "+CollectionPath(id, ""))
		})
		return len(store.Endpoints) < before
	})
}

// CollectionPath is the path an endpoint's override is stored under, and
// the name a security scheme's credential is: the specs of a project may
// have the same endpoints and schemes.
func CollectionPath(collectionID, path string) string {
	if collectionID == "" {
		return path
	}
	return "[" + collectionID + "]" + path
}

// CollectionSpecPath locates a collection's spec, "" if it has none.
func (s *Store) CollectionSpecPath(c Collection) string {
	if !filepath.IsLocal(c.Spec) {
		return ""
	}
	return s.scopedPath(c.Spec)
}

// ImportCollection stores a spec as a collection called name. If one was
// imported from the same source, only its spec is replaced, which is
// reported by updated.
func (s *Store) ImportCollection(name, source string, spec []byte) (c Collection, updated bool, err error) {
	var writeErr error
	err = s.updateSavedRequests(func(store *SavedRequestsStore) bool {
		i := slices.IndexFunc(store.Collections, func(c Collection) bool { return c.Source == source && c.Spec != "" })
		if updated = i >= 0; updated {
			c = store.Collections[i]
		} else {
			c = Collection{ID: uuid.NewString(), Name: store.uniqueName(name), Source: source}
			c.Spec = filepath.ToSlash(filepath.Join(specsDir, c.ID+".spec"))
			store.Collections = append(store.Collections, c)
		}
		writeErr = atomicWrite(s.scopedPath(c.Spec), spec)
		return writeErr == nil && !updated
	})
	return c, updated, cmp.Or(writeErr, err)
}

// specsDir holds the specs of collections. It is a directory of its own so
// that none is taken for the project's main spec.
const specsDir = "specs"
