package storage

import (
	"errors"
	"os"
	"testing"
)

func TestCollectionsAreIndependent(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir, dir)
	a, err := s.AddCollection(Collection{Name: "Shop"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := s.AddCollection(Collection{Name: "Shop"})
	if b.Name != "Shop (2)" || a.ID == b.ID {
		t.Errorf("%+v %+v", a, b)
	}
	for _, id := range []string{a.ID, b.ID, ""} {
		s.AddCustomTag(CustomTag{Name: "Orders", CollectionID: id})
		s.AddSavedRequest(SavedRequest{Name: "r", Tag: "Orders", ManualRequestState: ManualRequestState{CollectionID: id}})
	}
	if ok, err := s.RenameCustomTag(a.ID, "Orders", "Sales"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	store := s.LoadSavedRequests()
	if len(store.CustomTags) != 3 || store.Requests[0].Tag != "Sales" || store.Requests[1].Tag != "Orders" || store.Requests[2].Tag != "Orders" {
		t.Errorf("%+v", store)
	}
	// Deleting a folder keeps its requests.
	if ok, _ := s.DeleteCustomTag(a.ID, "Sales"); !ok || s.LoadSavedRequests().Requests[0].Tag != "" {
		t.Errorf("%+v", s.LoadSavedRequests())
	}
	if err := s.DeleteCollection(a.ID); err != nil {
		t.Fatal(err)
	}
	store = s.LoadSavedRequests()
	if len(store.Collections) != 1 || len(store.Requests) != 2 || len(store.CustomTags) != 2 {
		t.Errorf("%+v", store)
	}
	if err := s.UpdateCollection(a.ID, func(*Collection) {}); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if err := s.UpdateCollection(b.ID, func(c *Collection) { c.Name = "Pay" }); err != nil || s.Collection(b.ID).Name != "Pay" {
		t.Errorf("%v %+v", err, s.Collection(b.ID))
	}
	// Saved by a window that didn't know the collection was gone.
	s.AddSavedRequest(SavedRequest{Name: "late", ManualRequestState: ManualRequestState{CollectionID: a.ID}})
	if late := s.LoadSavedRequests().Requests[2]; late.CollectionID != "" || late.Tag != "default" {
		t.Errorf("%+v", late)
	}
}

func TestFilesWithoutCollectionsStillLoad(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir, dir)
	if err := atomicWrite(s.savedRequestsPath(), []byte(`{"version":"1.0","requests":[{"method":"GET","path":"/a","id":"1","name":"A","tag":"pet"}],"customTags":[{"name":"pet"}]}`)); err != nil {
		t.Fatal(err)
	}
	store := s.LoadSavedRequests()
	if len(store.Requests) != 1 || store.Requests[0].Tag != "pet" || store.Requests[0].CollectionID != "" || s.Collection("") != nil {
		t.Errorf("%+v", store)
	}
}

func TestImportCollection(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir, dir)
	a, updated, err := s.ImportCollection("API", "https://a.example/spec", []byte("one"))
	if err != nil || updated {
		t.Fatal(updated, err)
	}
	b, _, _ := s.ImportCollection("API", "https://b.example/spec", []byte("other"))
	if b.ID == a.ID || b.Name != "API (2)" {
		t.Errorf("%+v", b)
	}
	s.UpdateCollection(a.ID, func(c *Collection) { c.Name, c.Auth = "Mine", &RequestAuth{Type: AuthBearer, Value: "t"} })
	again, updated, err := s.ImportCollection("API", "https://a.example/spec", []byte("two"))
	if err != nil || !updated || again.ID != a.ID || again.Name != "Mine" || again.Auth == nil {
		t.Errorf("%+v %v %v", again, updated, err)
	}
	if data, _ := os.ReadFile(s.CollectionSpecPath(again)); string(data) != "two" {
		t.Errorf("spec %q", data)
	}
	if found := findSpecFile(dir); found != "" {
		t.Errorf("%s would be taken for the project's own spec", found)
	}
	if path := s.CollectionSpecPath(Collection{Spec: "../../secret"}); path != "" {
		t.Errorf("a path outside of the project: %s", path)
	}

	// The same endpoint in two collections and the first spec.
	for _, id := range []string{"", a.ID, b.ID} {
		s.SaveEndpointOverride("get", CollectionPath(id, "/x"), EndpointOverride{Body: id})
	}
	if err := s.DeleteCollection(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.CollectionSpecPath(a)); !os.IsNotExist(err) {
		t.Error("the spec is still there")
	}
	if len(s.LoadOverrides().Endpoints) != 2 || s.GetEndpointOverride("get", CollectionPath(a.ID, "/x")) != nil {
		t.Errorf("%+v", s.LoadOverrides())
	}
}
