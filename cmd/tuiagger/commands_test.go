package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/valVK/tuiagger/internal/storage"
)

func exec(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestImportFromURL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	spec, err := os.ReadFile("../../internal/openapi/testdata/petstore.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			io.WriteString(w, "<html><body>Sign in</body></html>")
			return
		}
		w.Write(spec)
	}))
	defer srv.Close()

	if code, _, stderr := exec("import", "Pets", srv.URL+"/login"); code != 1 || !strings.Contains(stderr, "not imported") {
		t.Errorf("an HTML page was imported: %d %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(home, ".tuiagger", "Pets")); err == nil {
		t.Error("a failed import left a collection behind")
	}
	code, stdout, stderr := exec("import", "Pets", srv.URL+"/api/openapi.json")
	if code != 0 || !strings.Contains(stdout, "19 operations") {
		t.Fatalf("%d %q %q", code, stdout, stderr)
	}
	if code, _, stderr := exec("import", "Pets", srv.URL+"/api/openapi.json"); code != 1 || !strings.Contains(stderr, "--force") {
		t.Errorf("replaced without --force: %d %q", code, stderr)
	}
	if code, _, stderr := exec("import", "Pets", srv.URL+"/api/openapi.json", "--force"); code != 0 {
		t.Errorf("--force failed: %q", stderr)
	}

	got := stubTUI(t)
	if code, _, stderr := exec("Pets"); code != 0 {
		t.Fatal(stderr)
	}
	if got.model.Origin != srv.URL+"/api/openapi.json" || !strings.HasPrefix(got.model.Source, home) {
		t.Errorf("origin %q, source %q", got.model.Origin, got.model.Source)
	}
	if server := got.model.Spec.Spec.Servers[0].URL; !strings.HasPrefix(server, srv.URL+"/") {
		t.Errorf("relative server resolved to %q", server)
	}
}

func TestImportPostmanAndRun(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var tokens []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokens = append(tokens, r.Header.Get("Authorization"))
		if r.URL.Path == "/missing" {
			w.WriteHeader(404)
		}
		io.WriteString(w, `{"token":"t1"}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte(text), 0o600)
		return path
	}
	collection := write("c.json", `{"info":{"name":"Shop","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
	 "auth":{"type":"bearer","bearer":[{"key":"token","value":"{{token}}"}]},
	 "item":[{"name":"Login","request":{"method":"POST","auth":{"type":"noauth"},"url":"{{baseUrl}}/login"},
	   "event":[{"listen":"test","script":{"exec":["pm.environment.set('token', pm.response.json().token); pm.test('ok', () => pm.response.to.have.status(200));"]}}]},
	  {"name":"Me","request":{"method":"GET","url":"{{baseUrl}}/me"}},
	  {"name":"Gone","request":{"method":"GET","url":"{{baseUrl}}/missing"}}]}`)
	env := write("e.json", `{"name":"local","values":[{"key":"baseUrl","value":"`+srv.URL+`","enabled":true}]}`)

	if code, _, _ := exec("import", "Shop", env); code != 1 {
		t.Error("an environment needs an existing collection")
	}
	if code, stdout, stderr := exec("import", "Shop", collection); code != 0 || !strings.Contains(stdout, "3 requests") || !strings.Contains(stdout, "run scripts") {
		t.Fatalf("%q %q", stdout, stderr)
	}
	if code, _, stderr := exec("import", "Shop", env); code != 0 {
		t.Fatal(stderr)
	}

	code, stdout, stderr := exec("run", "Shop", "--env", "local")
	if code != 1 || !strings.Contains(stdout, "2 passed, 1 failed") || !strings.Contains(stdout, "FAIL  Gone") {
		t.Errorf("%d\n%s%s", code, stdout, stderr)
	}
	if len(tokens) != 3 || tokens[0] != "" || tokens[1] != "Bearer t1" {
		t.Errorf("tokens %q", tokens)
	}
	if code, stdout, _ := exec("run", "Shop", "login", "--env=local"); code != 0 || !strings.Contains(stdout, "1 passed, 0 failed") {
		t.Errorf("filtered run: %d %s", code, stdout)
	}
	store, err := openStore("Shop")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range store.LoadEnvironments().Environments {
		if _, ok := e.Variables["token"]; ok {
			t.Error("a headless run changed the stored environment")
		}
	}
	for _, args := range [][]string{{"run"}, {"run", "Shop", "--env", "nope"}, {"run", "Shop", "nomatch"}, {"run", "Shop", "--oops"}, {"run", "Shop", "--env"}, {"run", "Nope"}} {
		if code, _, stderr := exec(args...); code != 1 || stderr == "" {
			t.Errorf("%v: exit %d, %q", args, code, stderr)
		}
	}
	code, stdout, _ = exec("run", "Shop", "--bail", "--env", "Nope-no")
	if code != 1 {
		t.Errorf("exit %d %s", code, stdout)
	}
}

func TestInitAndValidate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	original := stdin
	defer func() { stdin = original }()
	stdin = strings.NewReader("My API\n\nhttps://api.example.com\n")
	if code, _, stderr := exec("init", "Mine"); code != 0 {
		t.Fatal(stderr)
	}
	if code, _, stderr := exec("init", "Mine"); code != 1 || !strings.Contains(stderr, "already exists") {
		t.Errorf("%d %q", code, stderr)
	}
	if code, stdout, _ := exec("validate", "Mine"); code != 0 || !strings.Contains(stdout, "No problems") {
		t.Errorf("%d %q", code, stdout)
	}
	bad := filepath.Join(t.TempDir(), "bad.yaml")
	os.WriteFile(bad, []byte("openapi: 3.0.3\ninfo: {title: T, version: '1'}\npaths: {/a: {get: {}}}\n"), 0o600)
	if code, stdout, stderr := exec("validate", bad); code != 1 || !strings.Contains(stdout, "GET /a: no responses") || !strings.Contains(stderr, "1 problems") {
		t.Errorf("%d %q %q", code, stdout, stderr)
	}
}

// A collection that happens to be called like a subcommand still opens.
func TestCollectionNamedLikeCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if code, _, stderr := exec("run"); code != 1 || !strings.Contains(stderr, "usage") {
		t.Errorf("%d %q", code, stderr)
	}
	if _, err := storage.CreateCollection("run", []byte(`{"openapi":"3.0.3","info":{"title":"R","version":"1"},"paths":{}}`), "", false); err != nil {
		t.Fatal(err)
	}
	got := stubTUI(t)
	if code, _, stderr := exec("run"); code != 0 || !got.called {
		t.Errorf("%d %q", code, stderr)
	}
}
