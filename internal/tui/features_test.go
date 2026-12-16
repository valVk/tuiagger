package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/storage"
)

// specModel builds a sized model with a store from inline YAML.
func specModel(t *testing.T, client request.HTTPClient, text string) Model {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.yaml")
	if err := os.WriteFile(path, []byte("openapi: 3.0.3\ninfo: {title: T, version: '1'}\n"+text), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := openapi.ParseOpenAPISpec(path)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewStore(dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(spec, "").WithServices(client, store)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return next.(Model)
}

// press sends a key and runs the command it returns to completion.
func press(m Model, msg tea.KeyMsg) Model {
	next, cmd := m.Update(msg)
	m = next.(Model)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	return m
}

func runeKey(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

func TestSearchFiltersAndRestores(t *testing.T) {
	m := sizedModel(t)
	total := len(m.FlatList)
	m = typeText(step(m, "/"), "post user")
	if !m.Search.Typing || len(m.FlatList) == 0 {
		t.Fatalf("expected results while typing, got %+v", m.FlatList)
	}
	for _, item := range m.FlatList {
		if item.Type == ItemEndpoint && item.Endpoint.Method != openapi.MethodPost {
			t.Errorf("unexpected match %s %s", item.Endpoint.Method, item.Endpoint.Path)
		}
	}
	// 'q' is text here, not quit.
	if typeText(m, "q").Quitting {
		t.Error("typing q in the search quit the app")
	}
	m = step(m, "enter")
	picked := m.selectedItem()
	if m.Search.Typing || picked == nil || picked.Type != ItemEndpoint {
		t.Fatalf("expected an endpoint selected after enter, got %+v", picked)
	}
	path := picked.Endpoint.Path
	m = step(m, "esc")
	if m.Search.Query != "" || len(m.FlatList) < total {
		t.Errorf("esc did not restore the list")
	}
	if got := m.selectedItem(); got.Type != ItemEndpoint || got.Endpoint.Path != path {
		t.Errorf("selection lost after clearing the search: %+v", got)
	}

	m = typeText(step(m, "/"), "zzzz")
	if !strings.Contains(m.View(), "no matches") {
		t.Error("expected a no-matches message")
	}
	step(m, "down", "up", "enter", "j", "k", "enter", "t", "e", "+", "-", "x", "i") // must not panic on an empty list
}

func TestSchemaBrowser(t *testing.T) {
	m := step(sizedModel(t), "S")
	if !m.ShowSchemas || !strings.Contains(m.View(), "SCHEMAS") {
		t.Fatal("expected the schema browser")
	}
	m = typeText(step(m, "/"), "pet")
	if out := ansi.Strip(m.View()); !strings.Contains(out, "photoUrls") {
		t.Errorf("expected Pet's outline, got:\n%s", out)
	}
	if m = step(m, "enter", "esc"); m.ShowSchemas {
		t.Error("esc did not close the browser")
	}
}

func TestSavedRequestShowsDetailsAndResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "PONG") }))
	defer srv.Close()
	m := specModel(t, srv.Client(), "servers: [{url: '"+srv.URL+"'}]\npaths: {}\n")
	sr := storage.SavedRequest{Name: "ping", Tag: "default"}
	sr.Method, sr.Path = "GET", "/ping"
	if _, err := m.Store.AddSavedRequest(sr); err != nil {
		t.Fatal(err)
	}
	m = m.refreshSavedRequests()
	m = step(m, "enter", "j")
	if !strings.Contains(m.renderRightPanel(30, 90), "/ping") {
		t.Fatal("saved request details are not shown")
	}
	m = press(m, runeKey('e'))
	if !strings.Contains(m.renderRightPanel(30, 90), "PONG") {
		t.Errorf("response not shown:\n%s", m.renderRightPanel(30, 90))
	}
}

func TestPublicOperationGetsNoCredentials(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { auth = r.Header.Get("Authorization") }))
	defer srv.Close()
	m := specModel(t, srv.Client(), `servers: [{url: '`+srv.URL+`'}]
security: [{tok: []}]
paths:
  /public: {get: {security: [], responses: {'200': {description: ok}}}}
  /private: {get: {responses: {'200': {description: ok}}}}
components: {securitySchemes: {tok: {type: http, scheme: bearer}}}
`)
	m.Store.SetCredential("tok", "{{secret}}")
	m.Store.AddEnvironment("dev")
	m.Store.SetActiveEnvironment("dev")
	m.Store.SetEnvironmentVariable("dev", "secret", "S3")
	m = step(m, "enter", "j")
	m = press(m, runeKey('e'))
	if auth != "" {
		t.Errorf("credentials sent to a public operation: %q", auth)
	}
	m = step(m, "h", "j")
	press(m, runeKey('e'))
	if auth != "Bearer S3" {
		t.Errorf("got %q", auth)
	}
}

// Many specs describe their schemes but not which operations need them.
func TestCredentialIsSentIfTheSpecDoesNotSay(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { auth = r.Header.Get("Authorization") }))
	defer srv.Close()
	m := specModel(t, srv.Client(), `servers: [{url: '`+srv.URL+`'}]
paths:
  /a: {get: {responses: {'200': {description: ok}}}}
  /open: {get: {security: [], responses: {'200': {description: ok}}}}
components: {securitySchemes: {cert: {type: mutualTLS}, key: {type: apiKey, in: header, name: X-Key}, tok: {type: http, scheme: bearer}}}
`)
	m = press(step(m, "enter", "j"), runeKey('e'))
	if auth != "" {
		t.Errorf("sent %q without a credential", auth)
	}
	m.Store.SetCredential("tok", "T1")
	if out := screen(step(m, "t")); !strings.Contains(out, "tok (set)") {
		t.Errorf("try-it-out does not show the auth:\n%s", out)
	}
	if m = press(m, runeKey('e')); auth != "Bearer T1" || !strings.Contains(m.Viewer.curl(), "Authorization: Bearer T1") {
		t.Errorf("sent %q, curl %q", auth, m.Viewer.curl())
	}
	if press(step(m, "h", "j"), runeKey('e')); auth != "" {
		t.Errorf("sent %q to an operation documented as public", auth)
	}
}

// Some APIs exchange a key and a secret for the token of all other requests.
func TestTokenExchangeEndpoint(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"token": "JWT"}`)
	}))
	defer srv.Close()
	m := specModel(t, srv.Client(), `servers: [{url: '`+srv.URL+`'}]
paths:
  /auth/token: {get: {security: [{apiKeyAuth: [], apiKeyTokenAuth: []}], responses: {'200': {description: ok}}}}
  /deals: {get: {security: [{bearerAuth: [], apiKeyAuth: []}], responses: {'200': {description: ok}}}}
components: {securitySchemes: {
  bearerAuth: {type: http, scheme: bearer},
  apiKeyAuth: {type: apiKey, in: header, name: x-api-key},
  apiKeyTokenAuth: {type: apiKey, in: header, name: Authorization}}}
`)
	m.Store.AddEnvironment("dev")
	m.Store.SetActiveEnvironment("dev")
	m.Store.SetCredential("apiKeyAuth", "KEY")
	m.Store.SetCredential("apiKeyTokenAuth", "SECRET")
	m.Store.SetCredential("bearerAuth", "{{token}}")
	m = press(step(m, "enter", "j"), runeKey('e'))
	if got.Get("X-Api-Key") != "KEY" || got.Get("Authorization") != "SECRET" {
		t.Errorf("exchange sent %v", got)
	}
	m = step(typeText(step(m, "J", "="), "token"), "enter")
	press(step(m, "h", "j"), runeKey('e'))
	if got.Get("X-Api-Key") != "KEY" || got.Get("Authorization") != "Bearer JWT" {
		t.Errorf("after the exchange sent %v", got)
	}

	m.Store.UpdateCollection("", func(c *storage.Collection) {
		c.Auth = &storage.RequestAuth{Type: storage.AuthBearer, Value: "OTHER"}
	})
	m = m.refreshSavedRequests()
	m.Width, m.Height = 200, 40
	if out := screen(step(m, "g")); !strings.Contains(out, "instead of apiKeyAuth (set) + apiKeyTokenAuth (set)") {
		t.Errorf("the replaced auth is not shown:\n%s", out)
	}
}

func TestServerVariableMayDifferFromTheSpecsList(t *testing.T) {
	m := specModel(t, nil, `servers: [{url: 'https://{environment}.example.com', variables: {environment: {default: apiqa, enum: [apiqa, apidev]}}}]
paths:
  /x: {get: {responses: {'200': {description: ok}}}}
`)
	m.Store.AddEnvironment("dev")
	m.Store.SetActiveEnvironment("dev")
	m.Store.SetEnvironmentVariable("dev", "environment", "dev29.api")
	if got := m.baseURL(""); got != "https://dev29.api.example.com" {
		t.Errorf("base URL %q", got)
	}
	m.Width, m.Height = 140, 40
	if out := screen(step(m, ",")); !strings.Contains(out, "{environment} = dev29.api  not listed in the spec: apiqa | apidev") {
		t.Errorf("servers:\n%s", out)
	}
}

func TestBaseURLVariableHostsRelativeServer(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { path = r.URL.Path }))
	defer srv.Close()
	m := specModel(t, srv.Client(), "servers: [{url: /api}]\npaths:\n  /x: {get: {responses: {'200': {description: ok}}}}\n")
	m = press(step(m, "enter", "j"), runeKey('e'))
	if !strings.Contains(m.Viewer.Response.Error, "baseUrl") || !strings.Contains(m.View(), "baseUrl") {
		t.Errorf("expected a visible hint about baseUrl, got %q", m.Viewer.Response.Error)
	}
	m.Store.AddEnvironment("dev")
	m.Store.SetActiveEnvironment("dev")
	m.Store.SetEnvironmentVariable("dev", "baseUrl", srv.URL)
	press(m, runeKey('e'))
	if path != "/api/x" {
		t.Errorf("got path %q", path)
	}
}

func TestEnumSelectionSurvivesCommit(t *testing.T) {
	m := specModel(t, nil, "paths:\n  /x: {get: {parameters: [{name: s, in: query, schema: {type: string, enum: [a, b]}}], responses: {'200': {description: ok}}}}\n")
	m = step(m, "enter", "j", "t", "i", "right", "right", "enter")
	if got := m.TryIt.ParamValues["s"]; got != "b" {
		t.Errorf("got %q, want b", got)
	}
}

func TestExamplesCycleInBody(t *testing.T) {
	m := specModel(t, nil, `paths:
  /x:
    post:
      requestBody: {content: {application/json: {schema: {type: object, properties: {gen: {type: string}}}, examples: {one: {value: {k: 1}}, two: {value: {k: 2}}}}}}
      responses: {'200': {description: ok}}
`)
	m = step(m, "enter", "j", "t")
	for i, want := range []string{`"k": 1`, `"k": 2`, `"gen"`, `"k": 1`} {
		if !strings.Contains(m.TryIt.Body, want) {
			t.Errorf("step %d: body %q lacks %s", i, m.TryIt.Body, want)
		}
		if !m.TryIt.BodyFocused {
			m = step(m, "j")
		}
		m = step(m, "n")
	}
}

func TestXMLBodyUsesSchemaRootName(t *testing.T) {
	content := map[string]openapi.MediaType{"application/xml": {Schema: &openapi.Schema{
		Type: []string{"object"}, XMLName: "pet", Properties: []openapi.Property{{Name: "id", Schema: &openapi.Schema{Type: []string{"integer"}}}},
	}}}
	if got := scaffoldFor(content, "application/xml", true); !strings.Contains(got, "<pet>") {
		t.Errorf("got %s", got)
	}
}

func TestTextHelpersRespectWideCharacters(t *testing.T) {
	for _, l := range renderMarkdown("привет мир, это описание", 8) {
		if plain := ansi.Strip(l); ansi.StringWidth(plain) > 8 || strings.ContainsRune(plain, '�') {
			t.Errorf("bad line %q", plain)
		}
	}
	if got := truncate("привет", 4); got != "пр.." {
		t.Errorf("got %q", got)
	}
}

func TestLongLinesDoNotBreakTheLayout(t *testing.T) {
	m := specModel(t, nil, "paths:\n  /x: {get: {operationId: "+strings.Repeat("long", 80)+", responses: {'200': {description: "+strings.Repeat("d", 400)+"}}}}\n")
	m = step(m, "enter", "j")
	if got := strings.Count(m.View(), "\n") + 1; got != 40 {
		t.Errorf("view is %d rows, want 40", got)
	}
}

func TestSaveResponseWritesRawBytes(t *testing.T) {
	t.Chdir(t.TempDir())
	raw := []byte{0, 1, 2, 0xff}
	msg := saveResponseCmd(&request.Response{Raw: raw, Headers: map[string]string{"Content-Type": "image/png"}})().(responseSavedMsg)
	if msg.err != nil || filepath.Ext(msg.path) != ".png" {
		t.Fatalf("unexpected result %+v", msg)
	}
	if got, _ := os.ReadFile(msg.path); string(got) != string(raw) {
		t.Errorf("got %v", got)
	}
}

func TestWebhooksAreNotExecutable(t *testing.T) {
	m := specModel(t, nil, "paths: {}\n")
	m.Spec.Endpoints = []openapi.ParsedEndpoint{{Path: "evt", Method: "post", Operation: &openapi.Operation{}, Tags: []string{"webhooks"}, Webhook: true}}
	m.Spec.Tags = []string{"webhooks"}
	m = step(m.withSpec("", m.Spec).relist(), "enter", "j", "t")
	if m.Mode != ModeBrowse || m.Notice == "" {
		t.Errorf("expected a notice instead of try-it-out, mode %v notice %q", m.Mode, m.Notice)
	}
	if m = step(m, "e"); m.Loading {
		t.Error("webhook was executed")
	}
}

func TestExternalEditorRoundTrip(t *testing.T) {
	m := specModel(t, nil, "paths:\n  /x: {post: {responses: {'200': {description: ok}}}}\n")
	m = step(m, "enter", "j", "t", "j")
	if !m.TryIt.BodyFocused {
		t.Fatal("setup: body not focused")
	}
	if _, cmd := m.Update(runeKey('E')); cmd == nil {
		t.Fatal("E did nothing")
	}
	next, _ := m.Update(bodyEditedMsg{text: "edited"})
	if got := next.(Model).TryIt.Body; got != "edited" {
		t.Errorf("got %q", got)
	}
	next, _ = m.Update(bodyEditedMsg{err: io.EOF})
	if next.(Model).Notice == "" {
		t.Error("editor failure is not reported")
	}
}

func TestOAuthClientCredentials(t *testing.T) {
	var form url.Values
	var user, pass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		form = r.Form
		user, pass, _ = r.BasicAuth()
		json.NewEncoder(w).Encode(map[string]string{"access_token": "TOKEN"})
	}))
	defer srv.Close()
	m := specModel(t, srv.Client(), `paths: {}
components: {securitySchemes: {o: {type: oauth2, flows: {clientCredentials: {tokenUrl: '`+srv.URL+`', scopes: {read: r}}}}}}
`)
	m = step(m, ",", "tab", "t")
	if !m.Info.Auth.Form.Active || !strings.Contains(m.View(), srv.URL) {
		t.Fatal("expected the token form with its destination")
	}
	m = typeText(step(typeText(m, "iq"), "tab"), "secret")
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if user != "iq" || pass != "secret" || form.Get("grant_type") != "client_credentials" || form.Get("scope") != "read" {
		t.Errorf("unexpected request: %s:%s %v", user, pass, form)
	}
	auth := m.Store.LoadAuth()
	if auth.Credentials["o"] != "TOKEN" || auth.OAuth["o"].ClientID != "iq" {
		t.Errorf("not stored: %+v", auth)
	}
}

func TestPanelsFillTheTerminalWidth(t *testing.T) {
	m := sizedModel(t)
	for _, width := range []int{80, 120, 149, 200} {
		for _, keys := range [][]string{{}, {"["}, {"m"}} {
			next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 41})
			rows := strings.Split(step(next.(Model), keys...).View(), "\n")
			if len(rows) != 41 {
				t.Errorf("width %d, keys %v: %d rows, want 41", width, keys, len(rows))
			}
			for i, l := range rows {
				if got := ansi.StringWidth(l); got != width {
					t.Errorf("width %d, keys %v: row %d is %d columns", width, keys, i, got)
					break
				}
			}
		}
	}
}

func TestInfoPopupFitsShortTerminal(t *testing.T) {
	m := sizedModel(t)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m = step(next.(Model), ",")
	for _, heading := range []string{"SERVERS", "AUTH", "ENVIRONMENTS"} {
		out := ansi.Strip(m.View())
		if rows := strings.Count(out, "\n") + 1; rows != 24 {
			t.Errorf("%s: %d rows, want 24", heading, rows)
		}
		if !strings.Contains(out, heading) {
			t.Errorf("active section %s is not visible", heading)
		}
		m = step(m, "tab")
	}
}
