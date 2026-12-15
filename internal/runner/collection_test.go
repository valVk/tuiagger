package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

func TestAuthOrder(t *testing.T) {
	srv, other := newEcho(t, 200, `{}`), newEcho(t, 200, `{}`)
	bearer := func(token string) *storage.RequestAuth {
		return &storage.RequestAuth{Type: storage.AuthBearer, Value: token}
	}
	none := &storage.RequestAuth{Type: storage.AuthNone}
	global := &storage.RequestAuth{Type: storage.AuthSchemes, Schemes: []string{"global"}}
	for _, test := range []struct {
		name                string
		request, collection *storage.RequestAuth
		otherHost           bool
		want                string
	}{
		{"request", bearer("r"), bearer("c"), false, "Bearer r"},
		{"request none", none, bearer("c"), false, ""},
		{"collection", nil, bearer("{{v}}"), false, "Bearer from-collection"},
		{"collection none", nil, none, false, ""},
		{"global", nil, nil, false, "Bearer g"},
		{"collection on its host", nil, bearer("c"), true, "Bearer c"},
		{"global stays home", nil, nil, true, ""},
		{"public operation", nil, bearer("c"), false, ""},
		{"global chosen by name", nil, global, true, "Bearer g"},
	} {
		req := srv.request(Request{Auth: test.request, CollectionID: "1"})
		req.Security = []openapi.SecurityRequirement{{"global": nil}}
		if req.Public = test.name == "public operation"; req.Public {
			req.Security = []openapi.SecurityRequirement{}
		}
		req.Schemes = map[string]openapi.SecurityScheme{"global": {Type: "http", Scheme: "bearer"}}
		req.Credentials = map[string]string{"global": "g"}
		req.Collection = &storage.Collection{ID: "1", Auth: test.collection, Variables: map[string]string{"v": "from-collection"}}
		req.Global = Global{Schemes: req.Schemes, Servers: req.Servers}
		target := srv
		if test.otherHost { // the collection's spec has a server of its own
			target, req.Servers = other, []openapi.Server{{URL: other.URL}}
		}
		got := Run(context.Background(), srv.Client(), Environment{}, req)
		if got.Failed() {
			t.Fatalf("%s: %s", test.name, got.Response.Error)
		}
		if sent := target.last.Header.Get("Authorization"); sent != test.want {
			t.Errorf("%s: sent %q, want %q", test.name, sent, test.want)
		}
		// Running it again from the history has to inherit again.
		if (test.collection != nil && got.History.Auth != test.request) || got.History.CollectionID != "1" {
			t.Errorf("%s: history has auth %+v", test.name, got.History.Auth)
		}
		if stored, _ := json.Marshal(got.History); test.request == nil && strings.Contains(string(stored), "from-collection") {
			t.Errorf("%s: credential in the history: %s", test.name, stored)
		}
	}
}

func TestCollectionVariables(t *testing.T) {
	srv := newEcho(t, 200, `{"token":"new"}`)
	dir := t.TempDir()
	store, _ := storage.NewStore(dir, dir)
	c, err := store.AddCollection(storage.Collection{Name: "Shop", Variables: map[string]string{"a": "collection", "b": "collection"}})
	if err != nil {
		t.Fatal(err)
	}
	req := srv.request(Request{Path: "/{{a}}/{{b}}", CollectionID: c.ID, Collection: &c})
	req.Captures = []storage.Capture{{Variable: "token", Path: "$.token"}}

	store.AddEnvironment("dev")
	store.SetEnvironmentVariable("dev", "a", "env")
	if err := Run(context.Background(), srv.Client(), Environment{}, req).ApplyEnvironment(store); err != nil {
		t.Fatal(err)
	}
	if srv.last.URL.Path != "/collection/collection" || store.Collection(c.ID).Variables["token"] != "new" {
		t.Errorf("%s, stored %v", srv.last.URL.Path, store.Collection(c.ID).Variables)
	}

	store.UpdateCollectionVariables(c.ID, nil, []string{"token"})
	store.SetActiveEnvironment("dev")
	if err := Run(context.Background(), srv.Client(), ActiveEnvironment(store), req).ApplyEnvironment(store); err != nil {
		t.Fatal(err)
	}
	_, inCollection := store.Collection(c.ID).Variables["token"]
	if srv.last.URL.Path != "/env/collection" || inCollection || ActiveEnvironment(store).Vars["token"] != "new" {
		t.Errorf("%s, environment %v", srv.last.URL.Path, ActiveEnvironment(store).Vars)
	}
}
