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
	path := filepath.Join(t.TempDir(), "spec.yaml")
	if err := os.WriteFile(path, []byte("openapi: 3.0.3\ninfo: {title: T, version: '1'}\n"+text), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := openapi.ParseOpenAPISpec(path)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewStore(t.TempDir(), t.TempDir())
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
	m = typeText(step(m, "f"), "post user")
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

	m = typeText(step(m, "f"), "zzzz")
	if !strings.Contains(m.View(), "no matches") {
		t.Error("expected a no-matches message")
	}
	step(m, "down", "up", "enter", "j", "k", "enter", "t", "e", "x", "c") // must not panic on an empty list
}

func TestSchemaBrowser(t *testing.T) {
	m := step(sizedModel(t), "S")
	if !m.ShowSchemas || !strings.Contains(m.View(), "SCHEMAS") {
		t.Fatal("expected the schema browser")
	}
	m = typeText(step(m, "f"), "pet")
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
	m = step(m, "j")
	press(m, runeKey('e'))
	if auth != "Bearer S3" {
		t.Errorf("got %q", auth)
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
		m = step(m, "x")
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
	m.AllTags = []string{"webhooks"}
	m.EndpointsByTag = openapi.GetEndpointsByTag(m.Spec.Endpoints)
	m = step(m.rebuildFlatList(), "enter", "j", "t")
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
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlE}); cmd == nil {
		t.Fatal("ctrl+e did nothing")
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
	m = step(m, "i", "tab", "o")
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
	m = step(next.(Model), "i")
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
