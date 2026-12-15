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

	if code, _, stderr := exec("import", "Pets", srv.URL+"/login"); code != 1 || !strings.Contains(stderr, "nothing imported") {
		t.Errorf("an HTML page was imported: %d %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(home, ".tuiagger", "Pets")); err == nil {
		t.Error("a failed import left a collection behind")
	}
	code, stdout, stderr := exec("import", "Pets", srv.URL+"/api/openapi.json")
	if code != 0 || !strings.Contains(stdout, "19 operations") {
		t.Fatalf("%d %q %q", code, stdout, stderr)
	}
	if code, stdout, stderr := exec("import", "Pets", srv.URL+"/api/openapi.json"); code != 0 || !strings.Contains(stdout, "into the existing collection") {
		t.Errorf("not updated: %d %q %q", code, stdout, stderr)
	}
	if code, _, stderr := exec("import", "Pets", srv.URL+"/api/openapi.json", "--force"); code != 0 {
		t.Errorf("--force failed: %q", stderr)
	}

	got := stubTUI(t)
	if code, _, stderr := exec("Pets"); code != 0 {
		t.Fatal(stderr)
	}
	if got.model.Collections[0].Source != srv.URL+"/api/openapi.json" || !strings.HasPrefix(got.model.Source, home) {
		t.Errorf("origin %q, source %q", got.model.Collections[0].Source, got.model.Source)
	}
	if server := got.model.Spec.Spec.Servers[0].URL; !strings.HasPrefix(server, srv.URL+"/") {
		t.Errorf("relative server resolved to %q", server)
	}
}

func TestImportSpecsAndRun(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, strings.TrimSpace(r.URL.Path+" "+r.Header.Get("Authorization")))
		if r.URL.Path == "/missing" {
			w.WriteHeader(404)
		}
		io.WriteString(w, `{"token":"t1"}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	spec := func(name, server string) string {
		path := filepath.Join(dir, name+".json")
		os.WriteFile(path, []byte(`{"openapi":"3.0.3","info":{"title":"`+name+`","version":"1"},"servers":[{"url":"`+server+`"}],"paths":{"/x":{"get":{"responses":{"200":{"description":"ok"}}}}}}`), 0o600)
		return path
	}
	shop, pay, mail := spec("Shop", srv.URL), spec("Pay", srv.URL+"/pay"), spec("Mail", srv.URL+"/mail")
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`{"info":{}}`), 0o600)

	if code, _, stderr := exec("import", "Proj", shop, bad); code != 1 || !strings.Contains(stderr, "nothing imported") {
		t.Errorf("%d %q", code, stderr)
	}
	if code, _, _ := exec("validate", "Proj"); code != 1 {
		t.Error("a failed import created the project")
	}
	if code, stdout, stderr := exec("import", "Proj", shop, pay); code != 0 || !strings.Contains(stdout, "Imported Shop 1: 1 operations") || !strings.Contains(stdout, "Pay 1 as collection Pay") {
		t.Fatalf("%q %q", stdout, stderr)
	}
	// Later, and again.
	if code, stdout, _ := exec("import", "Proj", mail); code != 0 || !strings.Contains(stdout, "as collection Mail") {
		t.Errorf("%q", stdout)
	}
	if code, stdout, _ := exec("import", "Proj", mail); code != 0 || !strings.Contains(stdout, "into the existing collection Mail") {
		t.Errorf("%q", stdout)
	}
	if code, stdout, _ := exec("import", "Proj", shop); code != 0 || !strings.Contains(stdout, "into the existing collection Shop") {
		t.Errorf("%q", stdout)
	}
	if code, _, _ := exec("import", "Proj", shop, "--force"); code != 0 {
		t.Error("--force does not replace the first spec")
	}
	if code, _, _ := exec("import", "Proj", shop, pay, "--force"); code != 1 {
		t.Error("--force took several specs")
	}

	if code, stdout, stderr := exec("validate", "Proj"); code != 0 || !strings.Contains(stdout, "in 3 operations") {
		t.Errorf("validate: %d %q %q", code, stdout, stderr)
	}

	store, err := openStore("Proj")
	if err != nil {
		t.Fatal(err)
	}
	collections := store.LoadSavedRequests().Collections
	if len(collections) != 3 {
		t.Fatalf("%+v", collections)
	}
	collections = collections[1:]
	save := func(name, collection, path string, extras storage.Extras) {
		store.AddSavedRequest(storage.SavedRequest{Name: name, Tag: "default", ManualRequestState: storage.ManualRequestState{Method: "GET", Path: path, CollectionID: collection, Extras: extras}})
	}
	store.UpdateCollection(collections[0].ID, func(c *storage.Collection) {
		c.Auth = &storage.RequestAuth{Type: storage.AuthBearer, Value: "{{token}}"}
	})
	save("Charge", collections[0].ID, "/charge", storage.Extras{})
	save("Login", "", "/login", storage.Extras{PostScript: "pm.environment.set('token', pm.response.json().token); pm.test('ok', () => pm.response.to.have.status(200));"})
	save("Gone", collections[1].ID, srv.URL+"/missing", storage.Extras{})
	store.AddEnvironment("local")

	code, stdout, stderr := exec("run", "Proj", "--env", "local")
	if code != 1 || !strings.Contains(stdout, "\nPay\nPASS  Charge") || !strings.Contains(stdout, "2 passed, 1 failed") || !strings.Contains(stdout, "\nMail\nFAIL  Gone") {
		t.Errorf("%d\n%s%s", code, stdout, stderr)
	}
	if len(sent) != 3 || sent[0] != "/login" || sent[1] != "/pay/charge Bearer t1" {
		t.Errorf("sent %q", sent)
	}
	if code, stdout, _ := exec("run", "Proj", "login", "--env=local"); code != 0 || !strings.Contains(stdout, "1 passed, 0 failed") {
		t.Errorf("filter by name: %d %s", code, stdout)
	}
	store.UpdateCollectionVariables(collections[0].ID, map[string]string{"token": "own"}, nil)
	if code, stdout, _ := exec("run", "Proj", "pay"); code != 0 || !strings.Contains(stdout, "1 passed, 0 failed") || sent[len(sent)-1] != "/pay/charge Bearer own" {
		t.Errorf("filter by collection: %d %s", code, stdout)
	}
	for _, e := range store.LoadEnvironments().Environments {
		if _, ok := e.Variables["token"]; ok {
			t.Error("a headless run changed the stored environment")
		}
	}
	for _, args := range [][]string{{"run"}, {"run", "Proj", "--env", "nope"}, {"run", "Proj", "nomatch"}, {"run", "Proj", "--oops"}, {"run", "Proj", "--env"}, {"run", "Nope"}} {
		if code, _, stderr := exec(args...); code != 1 || stderr == "" {
			t.Errorf("%v: exit %d, %q", args, code, stderr)
		}
	}
}

// The first spec can be deleted like any other.
func TestProjectWithoutFirstSpec(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var files []string
	for _, name := range []string{"One", "Two"} {
		path := filepath.Join(t.TempDir(), "spec.json")
		os.WriteFile(path, []byte(`{"openapi":"3.0.3","info":{"title":"`+name+`","version":"1"},"paths":{"/x":{"get":{"responses":{"200":{"description":"ok"}}}}}}`), 0o600)
		files = append(files, path)
	}
	exec("import", "Proj", files[0], files[1])
	store, _ := openStore("Proj")
	if err := store.DeleteCollection(""); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := exec("validate", "Proj"); code != 0 || !strings.Contains(stdout, "in 1 operations") {
		t.Errorf("%d %q %q", code, stdout, stderr)
	}
	got := stubTUI(t)
	if code, _, stderr := exec("Proj"); code != 0 || len(got.model.Collections) != 1 {
		t.Errorf("%d %q %+v", code, stderr, got.model.Collections)
	}
	if code, _, _ := exec("run", "Proj"); code != 1 {
		t.Error("ran nothing successfully")
	}
	if code, stdout, stderr := exec("import", "Proj", files[0]); code != 0 || !strings.Contains(stdout, "as collection One") {
		t.Errorf("%q %q", stdout, stderr)
	}
	if n := len(store.LoadSavedRequests().Collections); n != 2 {
		t.Errorf("%d collections", n)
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
