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
		req.Collection = &storage.Collection{ID: "1", Auth: test.collection, Variables: map[string]string{"v": "from-collection"}}
		req.Global = Global{Schemes: req.Schemes, Servers: req.Servers, Credentials: map[string]string{"global": "g"}}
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
	if srv.last.URL.Path != "/collection/collection" || inCollection || ActiveEnvironment(store).Vars["token"] != "new" {
		t.Errorf("%s, environment %v", srv.last.URL.Path, ActiveEnvironment(store).Vars)
	}

	// Stored where it has an effect.
	if err := StoreVariables(store, "dev", c.ID, map[string]string{"a": "new", "other": "x"}, []string{"b", "token"}); err != nil {
		t.Fatal(err)
	}
	own, env := store.Collection(c.ID).Variables, ActiveEnvironment(store).Vars
	if len(own) != 1 || own["a"] != "new" || len(env) != 2 || env["a"] != "env" || env["other"] != "x" {
		t.Errorf("collection %v, environment %v", own, env)
	}
}

// A collection's spec has credentials of its own; the first spec's stand in
// for missing ones of the same scheme, but only on that one's server.
func TestCredentialsOfSpecs(t *testing.T) {
	srv, other := newEcho(t, 200, `{}`), newEcho(t, 200, `{}`)
	bearer := openapi.SecurityScheme{Type: "http", Scheme: "bearer"}
	key := openapi.SecurityScheme{Type: "apiKey", In: "header", Name: "Authorization"}
	byName := &storage.RequestAuth{Type: storage.AuthSchemes, Schemes: []string{"token"}}
	for _, test := range []struct {
		name      string
		own       string
		scheme    openapi.SecurityScheme
		auth      *storage.RequestAuth
		otherHost bool
		path      string
		want      string
	}{
		{name: "own", own: "own", scheme: bearer, want: "Bearer own"},
		{name: "own on its server", own: "own", scheme: bearer, otherHost: true, want: "Bearer own"},
		{name: "own stays there", own: "own", scheme: bearer, path: other.URL + "/x"},
		{name: "main", scheme: bearer, want: "Bearer main"},
		{name: "main stays there", scheme: bearer, otherHost: true},
		{name: "main stays there if its name is chosen", scheme: bearer, auth: byName, otherHost: true},
		{name: "another kind of scheme", scheme: key},
	} {
		req := srv.request(Request{Auth: test.auth, CollectionID: "1", Collection: &storage.Collection{ID: "1", Spec: "specs/1.spec"}})
		req.Global = Global{Schemes: map[string]openapi.SecurityScheme{"token": bearer}, Servers: req.Servers, Credentials: map[string]string{"token": "main"}}
		req.Schemes = map[string]openapi.SecurityScheme{"token": test.scheme}
		req.Security = []openapi.SecurityRequirement{{"token": nil}}
		req.Credentials = map[string]string{"token": test.own}
		target := srv
		if test.path != "" {
			target, req.Path = other, test.path
		}
		if test.otherHost {
			target, req.Servers = other, []openapi.Server{{URL: other.URL}}
		}
		got := Run(context.Background(), srv.Client(), Environment{}, req)
		if got.Failed() {
			t.Fatalf("%s: %s", test.name, got.Response.Error)
		}
		if sent := target.last.Header.Get("Authorization"); sent != test.want {
			t.Errorf("%s: sent %q, want %q", test.name, sent, test.want)
		}
		if withheld := test.want == "" && test.scheme.Type == "http"; withheld != strings.Contains(strings.Join(got.Console, ""), "is not sent to") {
			t.Errorf("%s: console %q", test.name, got.Console)
		}
	}
}

// VARIABLES.md describes this way to use one random value twice.
func TestRandomValueFromScript(t *testing.T) {
	srv := newEcho(t, 200, `{}`)
	req := srv.request(Request{Path: "/{{id}}/{{id}}"})
	req.PreScript = "pm.variables.set('id', pm.variables.replaceIn('{{fake.uuid}}'));"
	if got := Run(context.Background(), srv.Client(), Environment{}, req); got.Failed() {
		t.Fatal(got.Response.Error)
	}
	if parts := strings.Split(srv.last.URL.Path, "/"); len(parts) != 3 || len(parts[1]) != 36 || parts[1] != parts[2] {
		t.Errorf("sent %s", srv.last.URL.Path)
	}
}

func TestWrongFakeCallIsNotSent(t *testing.T) {
	srv := newEcho(t, 200, `{}`)
	for _, req := range []Request{
		{Path: "/{{fake.nope}}"},
		{Path: "/x", Method: "POST", ContentType: "application/json", Body: `{"a": {{fake.number(x,y)}}}`},
		{Path: "/x", CustomParams: []storage.CustomParameter{{Name: "q", In: "query", Value: "{{fake.nope}}", Enabled: true}}},
	} {
		if got := Run(context.Background(), srv.Client(), Environment{}, srv.request(req)); !strings.Contains(got.Response.Error, "fake.n") {
			t.Errorf("%+v: %q", req, got.Response.Error)
		}
	}
	if srv.last != nil {
		t.Error("a request was sent")
	}
}
