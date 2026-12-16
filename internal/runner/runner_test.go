package runner

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

// echo answers with JSON and records the last request.
type echo struct {
	*httptest.Server
	last *http.Request
	body string
	hits int
}

func newEcho(t *testing.T, status int, response string) *echo {
	e := &echo{}
	e.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		e.last, e.body = r, string(data)
		e.hits++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, response)
	}))
	t.Cleanup(e.Close)
	return e
}

func (e *echo) request(req Request) Request {
	req.Servers = []openapi.Server{{URL: e.URL}}
	if req.Method == "" {
		req.Method = "POST"
	}
	if req.Path == "" {
		req.Path = "/x"
	}
	if req.ContentType == "" {
		req.ContentType = "application/json"
	}
	return req
}

func TestPreScriptChangesRequest(t *testing.T) {
	srv := newEcho(t, 200, `{}`)
	req := srv.request(Request{
		Path: "/users/{{id}}", Body: `{"n":"{{once}}"}`,
		CustomParams: []storage.CustomParameter{{Name: "X-Old", Value: "1", In: "header", Enabled: true}},
		Extras: storage.Extras{PreScript: `
			pm.environment.set("id", 42);
			pm.variables.set("once", "local");
			pm.request.headers.upsert({key: "X-Sign", value: btoa(pm.request.body.raw.length + ":" + pm.environment.get("secret"))});
			pm.request.headers.remove("x-old");
			console.log("env", pm.environment.name, {a: [1]});`},
	})
	got := Run(context.Background(), srv.Client(), Environment{Name: "dev", Vars: map[string]string{"secret": "s"}}, req)
	if got.Failed() {
		t.Fatalf("failed: %s", got.Response.Error)
	}
	if srv.last.URL.Path != "/users/42" || srv.body != `{"n":"local"}` || srv.last.Header.Get("X-Old") != "" || srv.last.Header.Get("X-Sign") != "MTY6cw==" {
		t.Errorf("sent %s %q %v", srv.last.URL, srv.body, srv.last.Header)
	}
	if len(got.Set) != 1 || got.Set["id"] != "42" {
		t.Errorf("only environment changes persist, got %v", got.Set)
	}
	if !slices.Equal(got.Console, []string{`env dev {"a":[1]}`}) {
		t.Errorf("console %q", got.Console)
	}
	if got.History.Path != "/users/{{id}}" || len(got.History.Headers) != 1 || got.History.Headers[0].Key != "X-Old" {
		t.Errorf("history must hold the request as entered: %+v", got.History)
	}
}

func TestPostScriptTestsAndCaptures(t *testing.T) {
	srv := newEcho(t, 201, `{"token":"abc","items":[{"id":7}]}`)
	req := srv.request(Request{Extras: storage.Extras{
		Captures: []storage.Capture{{Variable: "token", Path: "$.token"}, {Variable: "gone", Path: "$.nope"}},
		PostScript: `
			pm.test("status", () => pm.response.to.have.status(201));
			pm.test("body", function () {
				const body = pm.response.json();
				pm.expect(body).to.have.property("token", "abc");
				pm.expect(body.items).to.be.an("array").that.is.not.empty;
				pm.expect(body.items[0]).to.eql({id: 7});
				pm.expect(body.items).to.have.lengthOf(1);
				pm.expect(body.items[0].id).to.be.above(5).and.to.be.below(8);
				pm.expect("hello").to.include("ell").and.not.match(/z/);
				pm.expect(pm.response.headers.get("content-type")).to.contain("json");
			});
			pm.test("fails", () => pm.expect(1).to.equal(2));
			pm.test("not ok", () => pm.response.to.not.be.ok);
			pm.test("old api", () => pm.response.to.have.status(201));
			pm.environment.set("id", pm.response.json().items[0].id);
			pm.environment.unset("stale");
			if (pm.environment.get("token") !== "abc") throw new Error("captures run first");`,
	}})
	got := Run(context.Background(), srv.Client(), Environment{Name: "dev", Vars: map[string]string{"stale": "1"}}, req)
	if got.ScriptError != "" {
		t.Fatal(got.ScriptError)
	}
	want := []Test{
		{"status", ""}, {"body", ""}, {"fails", "expected 1 to equal 2"},
		{"not ok", "expected response not to be ok but got 201"}, {"old api", ""},
	}
	if !slices.Equal(got.Tests, want) {
		t.Errorf("tests %+v", got.Tests)
	}
	if got.Set["token"] != "abc" || got.Set["id"] != "7" || !slices.Equal(got.Unset, []string{"stale"}) {
		t.Errorf("set %v unset %v", got.Set, got.Unset)
	}
	if !got.Failed() {
		t.Error("a failed test must fail the request")
	}
	if len(got.Console) != 2 || strings.Contains(strings.Join(got.Console, ""), "abc") {
		t.Errorf("console %q", got.Console)
	}
}

func TestScriptsAreContained(t *testing.T) {
	old := scriptTimeout
	scriptTimeout = 100 * time.Millisecond
	defer func() { scriptTimeout = old }()
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("s3cret"), 0o600)

	srv := newEcho(t, 200, `{}`)
	for name, source := range map[string]string{
		"endless loop":    `while (true) {}`,
		"recursion":       `(function f() { f(); })()`,
		"syntax error":    `this is not js`,
		"thrown":          "\n throw new Error('boom')",
		"no file access":  `require("fs")`,
		"no network":      `fetch("http://example.com")`,
		"attaching files": `pm.request.body.raw = "a=@` + secret + `"`,
	} {
		req := srv.request(Request{Body: "a=b", ContentType: bodyformat.Multipart, Extras: storage.Extras{PreScript: source}})
		got := Run(context.Background(), srv.Client(), Environment{}, req)
		if got.Response.Error == "" {
			t.Errorf("%s: the request was sent", name)
		}
		if name == "thrown" && got.Response.Error != "pre-request script: line 2: Error: boom" {
			t.Errorf("unhelpful error %q", got.Response.Error)
		}
	}
	if srv.hits > 0 {
		t.Errorf("%d requests sent despite failed scripts", srv.hits)
	}
	// A variable can't smuggle a file in either.
	req := srv.request(Request{Body: "a={{v}}", ContentType: bodyformat.Multipart, Extras: storage.Extras{PreScript: `pm.environment.set("v", "@` + secret + `")`}})
	Run(context.Background(), srv.Client(), Environment{}, req)
	if srv.hits != 1 || strings.Contains(srv.body, "s3cret") {
		t.Errorf("file content sent: %q", srv.body)
	}
}

func TestAuthentication(t *testing.T) {
	srv := newEcho(t, 200, `{}`)
	base := srv.request(Request{
		Security:    []openapi.SecurityRequirement{{"key": nil}},
		Schemes:     map[string]openapi.SecurityScheme{"key": {Type: "http", Scheme: "bearer"}},
		Credentials: map[string]string{"key": "spec-{{v}}"},
	})
	run := func(change func(*Request)) (Result, string) {
		req := base
		change(&req)
		got := Run(context.Background(), srv.Client(), Environment{Vars: map[string]string{"v": "1"}}, req)
		return got, srv.last.Header.Get("Authorization") + srv.last.Header.Get("X-Key")
	}
	got, sent := run(func(*Request) {})
	if sent != "Bearer spec-1" {
		t.Errorf("inherited: %q", sent)
	}
	if auth := got.History.Auth; auth == nil || !slices.Equal(auth.Schemes, []string{"key"}) || auth.Value != "" {
		t.Errorf("history must name the scheme without its credential: %+v", auth)
	}
	for want, auth := range map[string]storage.RequestAuth{
		"":              {Type: storage.AuthNone},
		"Bearer own-1":  {Type: storage.AuthBearer, Value: "own-{{v}}"},
		"Basic dTpw":    {Type: storage.AuthBasic, Value: "u:p"},
		"k":             {Type: storage.AuthAPIKey, Name: "X-Key", Value: "k"},
		"Bearer spec-1": {Type: storage.AuthSchemes, Schemes: []string{"key"}},
	} {
		if _, sent := run(func(r *Request) { r.Auth = &auth }); sent != want {
			t.Errorf("%s: sent %q, want %q", auth.Type, sent, want)
		}
	}
	// The spec's credentials stay with the spec's servers.
	got, sent = run(func(r *Request) {
		r.Servers = []openapi.Server{{URL: "https://api.example.com"}}
		r.Path = srv.URL + "/elsewhere"
	})
	if sent != "" || len(got.Console) != 1 {
		t.Errorf("credential leaked to another host: %q, console %q", sent, got.Console)
	}
}

func TestUndefinedVariableInURL(t *testing.T) {
	srv := newEcho(t, 200, `{}`)
	got := Run(context.Background(), srv.Client(), Environment{}, srv.request(Request{Path: "/a/{{typo}}"}))
	if !strings.Contains(got.Response.Error, "typo") || srv.hits > 0 {
		t.Errorf("error %q, %d hits", got.Response.Error, srv.hits)
	}
}

func TestHistoryRoundTripsSpecParameters(t *testing.T) {
	srv := newEcho(t, 200, `{}`)
	str := &openapi.Schema{Type: []string{"string"}}
	req := srv.request(Request{
		Method: "get", Path: "/p/{id}",
		SpecParams:  []openapi.Parameter{{Name: "id", In: "path", Required: true, Schema: str, Style: "simple"}, {Name: "q", In: "query", Schema: str, Style: "form"}, {Name: "c", In: "cookie", Schema: str, Style: "form"}, {Name: "off", In: "query", Schema: str, Style: "form"}},
		ParamValues: map[string]string{"id": "a b", "q": "{{v}}", "c": "1", "off": "x"}, Disabled: []string{"off"},
	})
	env := Environment{Vars: map[string]string{"v": "x&y"}}
	first := Run(context.Background(), srv.Client(), env, req)
	url, cookie := srv.last.URL.String(), srv.last.Header.Get("Cookie")
	if first.Failed() || url != "/p/a%20b?q=x%26y" || cookie != "c=1" {
		t.Fatalf("sent %s, cookie %q, error %q", url, cookie, first.Response.Error)
	}
	again := FromSaved("", first.History.ManualRequestState, &openapi.Spec{Servers: req.Servers}, nil, nil)
	Run(context.Background(), srv.Client(), env, again)
	if got := srv.last.URL.String(); got != url || srv.last.Header.Get("Cookie") != cookie {
		t.Errorf("replayed as %s", got)
	}
}

func TestServerURL(t *testing.T) {
	for text, want := range map[string]string{
		" https://api.example.com/v1/ ":    "https://api.example.com/v1",
		"http://{host}:{port}":             "http://{{host}}:{{port}}",
		"https://{{env}}.example.com/{a}x": "https://{{env}}.example.com/{{a}}x",
		"{{baseUrl}}":                      "{{baseUrl}}",
		"api.example.com":                  "",
		"ftp://example.com":                "",
		"https://":                         "",
		"https:///x":                       "",
		"https://a b":                      "",
		"https://example.com?x=1":          "",
	} {
		if got, err := ServerURL(text); got != want || (err != nil) != (want == "") {
			t.Errorf("%q: got %q, %v", text, got, err)
		}
	}
}

func TestServersOfACollection(t *testing.T) {
	spec := &openapi.Spec{Servers: []openapi.Server{{URL: "https://a"}, {URL: "https://b"}}}
	for want, c := range map[string]*storage.Collection{
		"https://a": nil, "https://b": {Server: 1}, "https://c": {Server: 1, CustomServer: "https://c"},
	} {
		req := FromSaved("x", storage.ManualRequestState{Path: "/"}, spec, c, nil)
		if got := ResolveBaseURL(req.Servers, req.Server, nil); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
