package tui

import (
	"fmt"
	"github.com/valVK/tuiagger/internal/request"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

const twoEndpoints = `
servers: [{url: SERVER}]
paths:
  /login:
    post:
      tags: [a]
      responses: {'200': {description: ok, content: {application/json: {schema: {type: object, properties: {token: {type: string}}}}, application/xml: {schema: {type: string}}}}}
  /me:
    get:
      tags: [a]
      responses: {'200': {description: ok}}
`

// loginModel serves a JSON login response and selects POST /login.
func loginModel(t *testing.T) (Model, *http.Request) {
	t.Helper()
	last := &http.Request{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*last = *r
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"user":{"id":7},"token":"tok-1","list":["alpha","beta","alphabet"]}`)
	}))
	t.Cleanup(srv.Close)
	m := specModel(t, srv.Client(), strings.Replace(twoEndpoints, "SERVER", srv.URL, 1))
	m.Store.AddEnvironment("dev")
	m.Store.SetActiveEnvironment("dev")
	return step(m, "enter", "j", "l"), last
}

func screen(m Model) string { return ansi.Strip(m.View()) }

func TestCaptureResponseValue(t *testing.T) {
	m, last := loginModel(t)
	m = press(m, runeKey('e'))
	// Line 4 of the indented body is "token".
	m = step(m, "J", "J", "J", "J", "=")
	if m.Viewer.Prompt != promptCapture || !strings.Contains(screen(m), "store $.token in variable") {
		t.Fatalf("no capture prompt:\n%s", screen(m))
	}
	if typed := typeText(m, "q"); typed.Quitting {
		t.Fatal("typing q in the prompt quit the app")
	}
	m = step(typeText(m, "bad name"), "enter")
	if !strings.Contains(m.Notice, "variable name") {
		t.Errorf("bad name accepted: %q", m.Notice)
	}
	m = step(typeText(step(m, "="), "token"), "enter")
	vars := func() map[string]string { return m.Store.LoadEnvironments().Environments[0].Variables }
	if vars()["token"] != "tok-1" {
		t.Fatalf("not stored: %v, notice %q", vars(), m.Notice)
	}
	// The rule survives and runs on the next execution.
	m.Store.SetEnvironmentVariable("dev", "token", "stale")
	m = press(m, runeKey('e'))
	if vars()["token"] != "tok-1" || !strings.Contains(screen(m), "capture: {{token}} from $.token") && !strings.Contains(strings.Join(m.renderEndpointLines(m.selectedItem().Endpoint, true, 100), "\n"), "$.token") {
		t.Errorf("rule not applied: %v", vars())
	}
	// Clearing the name removes it again, leaving no override behind.
	m = step(m, "J", "J", "J", "J", "=")
	m.Viewer.Input.SetValue("")
	m = step(m, "enter")
	if o := m.Store.GetEndpointOverride("post", "/login"); o != nil && len(o.Captures) > 0 {
		t.Errorf("rule still there: %+v", o)
	}
	_ = last
}

func TestResponseStaysWithItsEndpoint(t *testing.T) {
	m, _ := loginModel(t)
	m = press(m, runeKey('e'))
	if !strings.Contains(strings.Join(m.renderResponseBlock(80), "\n"), "tok-1") {
		t.Fatal("response not shown")
	}
	m = step(m, "h", "j")
	if m.renderResponseBlock(80) != nil {
		t.Error("the response is shown under another endpoint")
	}
	m = step(m, "k")
	if m.renderResponseBlock(80) == nil {
		t.Error("the response is gone after coming back")
	}
}

func TestResponseSearchAndFilter(t *testing.T) {
	m, _ := loginModel(t)
	m = press(m, runeKey('e'))
	m = step(typeText(step(m, "/"), "ALPHA"), "enter")
	first := m.Viewer.Cursor
	if !strings.Contains(m.Viewer.Lines[first], `"alpha"`) {
		t.Fatalf("cursor on %q", m.Viewer.Lines[first])
	}
	m = step(m, "n")
	if !strings.Contains(m.Viewer.Lines[m.Viewer.Cursor], "alphabet") {
		t.Errorf("n went to %q", m.Viewer.Lines[m.Viewer.Cursor])
	}
	if m = step(m, "n"); m.Viewer.Cursor != first {
		t.Error("n does not wrap around")
	}
	if m = step(m, "N"); m.Viewer.Cursor == first {
		t.Error("N does not go back")
	}
	if m = step(m, "N"); m.Viewer.Cursor != first {
		t.Error("N does not reach the previous match")
	}
	m = step(typeText(step(m, "/"), ".user"), "enter")
	if got := strings.Join(m.Viewer.Lines, ""); got != `{  "id": 7}` {
		t.Errorf("filtered to %q", got)
	}
	m = step(m, "J", "=")
	if m.Viewer.CapturePath != "$.user.id" {
		t.Errorf("capture path inside a filter is %q", m.Viewer.CapturePath)
	}
	m = step(m, "esc", "esc")
	if len(m.Viewer.Lines) < 5 || m.Viewer.Filter != "" {
		t.Error("esc did not restore the whole body")
	}
	m = step(typeText(step(m, "/"), ".nope"), "enter")
	if m.Notice == "" || len(m.Viewer.Lines) < 5 {
		t.Error("a path without a value must leave the body alone and say so")
	}
}

func TestCancelDropsLateResponse(t *testing.T) {
	m, _ := loginModel(t)
	next, cmd := m.Update(runeKey('e'))
	m = next.(Model)
	if !m.Loading || !strings.Contains(screen(m), "Esc: cancel") {
		t.Fatal("not loading")
	}
	if _, second := m.Update(runeKey('e')); second != nil {
		t.Error("a second request was started")
	}
	m = step(m, "esc")
	if m.Loading {
		t.Fatal("still loading after esc")
	}
	next, _ = m.Update(cmd())
	if m = next.(Model); m.Viewer.Response != nil || len(m.Store.LoadHistory().Entries) > 0 {
		t.Error("the cancelled request's result was applied")
	}
}

func TestHistoryOpensInBuilder(t *testing.T) {
	m, _ := loginModel(t)
	m = press(m, runeKey('e'))
	m = step(m, "H")
	if !strings.Contains(screen(m), "HISTORY 1") || !strings.Contains(screen(m), "/login") {
		t.Fatalf("history:\n%s", screen(m))
	}
	m = step(m, "enter")
	if m.Mode != ModeManual || m.Manual.Method != "POST" || m.Manual.Path != "/login" {
		t.Errorf("builder has %s %s", m.Manual.Method, m.Manual.Path)
	}
	m = step(m, "esc", "H", "x", "y", "x", "y", "enter", "esc")
	if n := len(m.Store.LoadHistory().Entries); n != 0 || m.ShowHistory {
		t.Errorf("%d entries left", n)
	}
}

func TestManualAuthAndPathParamsAreSaved(t *testing.T) {
	m, last := loginModel(t)
	m = step(m, "m", "A", "right", "right", "tab") // inherit -> none -> bearer
	m = step(typeText(m, "{{tk}}"), "enter")
	if m.Manual.Auth == nil || m.Manual.Auth.Type != storage.AuthBearer {
		t.Fatalf("auth %+v", m.Manual.Auth)
	}
	m.Store.SetEnvironmentVariable("dev", "tk", "secret")
	m = step(typeText(step(m, "p"), "/items/{id}"), "enter")
	m.Manual.Params = []storage.CustomParameter{{ID: "1", Name: "id", Value: "a/b", In: "path", Enabled: true}}
	m = press(m, runeKey('e'))
	if got := last.Header.Get("Authorization"); got != "Bearer secret" || last.URL.EscapedPath() != "/items/a%2Fb" {
		t.Errorf("sent %q to %s", got, last.URL.EscapedPath())
	}
	if !strings.Contains(strings.Join(m.renderManualLines(100), "\n"), "tok-1") {
		t.Error("response missing in the builder")
	}
	m = m.saveManualRequest("item", listGroup{Tag: "default"})
	saved := m.Store.LoadSavedRequests().Requests[0]
	if len(saved.PathParams) != 1 || saved.Auth == nil || saved.Auth.Value != "{{tk}}" {
		t.Errorf("saved %+v", saved)
	}
	again := m.enterManualEdit(&saved)
	if len(again.Manual.Params) != 1 || again.Manual.Params[0].In != "path" {
		t.Errorf("reopened with %+v", again.Manual.Params)
	}
	// Every type of the form can be reached and cancelled.
	m = step(again, "A", "left", "left", "tab", "tab", "right", "shift+tab", "down", "up", "esc")
	if m.Manual.Auth.Type != storage.AuthBearer {
		t.Error("esc changed the auth")
	}
}

func TestPasteCurl(t *testing.T) {
	m, _ := loginModel(t)
	original := readClipboard
	defer func() { readClipboard = original }()
	server := m.Spec.Spec.Servers[0].URL
	readClipboard = func() (string, error) {
		return "curl '" + server + "/items?x=1' -H 'X-A: b' -d '{\"a\":1}'", nil
	}
	m = press(m, runeKey('P'))
	if m.Mode != ModeManual || m.Manual.Path != "/items" || m.Manual.Method != "POST" || m.Manual.Body != `{"a":1}` || len(m.Manual.Params) != 2 {
		t.Errorf("builder has %+v, notice %q", m.Manual.request(), m.Notice)
	}
	readClipboard = func() (string, error) { return "hello", nil }
	if m = press(m, runeKey('P')); m.Manual.Path != "/items" || !strings.Contains(m.Notice, "not a curl command") {
		t.Errorf("notice %q", m.Notice)
	}
	// A similar host is not the same server.
	readClipboard = func() (string, error) { return "curl " + server + "9/items", nil }
	if m = press(m, runeKey('P')); m.Manual.Path != server+"9/items" {
		t.Errorf("path %q", m.Manual.Path)
	}
}

func TestAcceptPicker(t *testing.T) {
	m, last := loginModel(t)
	m = press(m, runeKey('e'))
	if got := last.Header.Get("Accept"); got != "application/json" {
		t.Errorf("default Accept %q", got)
	}
	m = press(step(m, "T"), runeKey('e'))
	if got := last.Header.Get("Accept"); got != "application/xml" {
		t.Errorf("picked Accept %q", got)
	}
	if m = step(m, "h", "j", "l", "T"); !strings.Contains(m.Notice, "Only one") {
		t.Errorf("notice %q", m.Notice)
	}
}

func TestScriptsAndTestsAreShown(t *testing.T) {
	m, _ := loginModel(t)
	m = m.withExtras(storage.Extras{
		PreScript:  `console.log("before")`,
		PostScript: `pm.test("good", () => {}); pm.test("bad", () => pm.expect(1).to.equal(2)); pm.environment.set("seen", "yes"); throw new Error("late")`,
	})
	m = press(m, runeKey('e'))
	text := ansi.Strip(strings.Join(m.renderEndpointLines(m.selectedItem().Endpoint, true, 100), "\n"))
	for _, want := range []string{"tests 1/2", "pass good", "fail bad", "expected 1 to equal 2", "before", "late", "scripts: pre-request (<), post-response (>)"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if m.Store.LoadEnvironments().Environments[0].Variables["seen"] != "yes" {
		t.Error("variable not stored")
	}
	// An edit in try-it-out must not drop them.
	m = step(m, "t", "esc")
	if m.extras().PreScript == "" {
		t.Error("scripts lost by try-it-out")
	}
}

func TestScriptEditedInEditor(t *testing.T) {
	m, _ := loginModel(t)
	next, _ := m.Update(scriptEditedMsg{post: true, text: "x()"})
	m = next.(Model)
	if got := m.Store.GetEndpointOverride("post", "/login"); got == nil || got.PostScript != "x()" || got.PreScript != "" {
		t.Errorf("stored %+v", got)
	}
	next, _ = m.Update(scriptEditedMsg{post: true})
	if m = next.(Model); m.Store.GetEndpointOverride("post", "/login") != nil {
		t.Error("an emptied script must leave no override")
	}
}

func TestSettings(t *testing.T) {
	m, _ := loginModel(t)
	m = gotoInfoSection(m, infoSettings)
	m = step(typeText(step(m, "enter"), "abc"), "enter")
	if !m.Info.Settings.Editing || m.Info.Settings.Status == "" {
		t.Error("a timeout of abc was accepted")
	}
	m.Info.Settings.Input.SetValue("")
	m = step(typeText(m, "5"), "enter", "j", "enter", "j", "j", "enter")
	want := storage.Settings{TimeoutSeconds: 5, NoRedirects: true, InsecureTLS: true}
	if got := m.Store.LoadSettings(); got != want {
		t.Errorf("stored %+v", got)
	}
	if c, ok := m.HTTPClient.(*http.Client); !ok || c.Timeout.Seconds() != 5 {
		t.Errorf("client not rebuilt: %T", m.HTTPClient)
	}
	if !strings.Contains(screen(m), "TLS not verified") {
		t.Error("no warning in the header")
	}
	m = step(typeText(step(m, "k", "enter"), "nonsense"), "enter")
	if !strings.Contains(m.Info.Settings.Status, "proxy") {
		t.Errorf("status %q", m.Info.Settings.Status)
	}
}

func TestProblemsSection(t *testing.T) {
	m := specModel(t, nil, "paths:\n  /a/{id}: {get: {x-team: core, responses: {}}}\n")
	if !strings.Contains(screen(m), "spec problems: 2") {
		t.Errorf("no badge:\n%s", screen(m))
	}
	m = gotoInfoSection(m, infoProblems)
	if !strings.Contains(screen(m), `path parameter "id" is not declared`) {
		t.Errorf("not listed:\n%s", screen(m))
	}
	m = step(m, "j", "j", "j", "k", "esc", "enter", "j")
	if !strings.Contains(screen(m), "x-team: core") {
		t.Error("extension not shown")
	}
}

func TestReloadFromOrigin(t *testing.T) {
	spec := "openapi: 3.0.3\ninfo: {title: New, version: '2'}\npaths: {/new: {get: {responses: {'200': {description: ok}}}}}\n"
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, spec)
	}))
	defer srv.Close()
	t.Setenv("HOME", t.TempDir())
	project, err := storage.CreateCollection("P", []byte("openapi: 3.0.3\ninfo: {title: T, version: '1'}\n"+twoEndpoints), srv.URL+"/openapi.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	local := project.Source
	m := specModel(t, nil, twoEndpoints).WithSource(local)
	store, _ := storage.NewStore(project.Path, project.Path)
	m = m.WithServices(nil, store)
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlR})
	if m.Spec.Spec.Info.Title != "New" || m.Spec.Spec.Servers[0].URL != srv.URL+"/" {
		t.Errorf("got %+v %+v", m.Spec.Spec.Info, m.Spec.Spec.Servers)
	}
	if data, _ := os.ReadFile(local); string(data) != spec {
		t.Error("local copy not updated")
	}
	status = 500
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlR})
	if m.SpecError != "" || m.Spec.Spec.Info.Title != "New" || !strings.Contains(m.Notice, "nothing changed") {
		t.Errorf("an unreachable origin must not take the collection away: %q %q", m.SpecError, m.Notice)
	}
	status, spec = 200, "<html>Sign in</html>"
	m = press(m, tea.KeyMsg{Type: tea.KeyCtrlR})
	if _, err := openapi.ParseOpenAPISpec(local); err != nil {
		t.Errorf("an HTML page overwrote the local copy: %v", err)
	}
}

// Every screen must fill the terminal exactly, whatever is open.
func TestNewScreensFitTerminal(t *testing.T) {
	m, _ := loginModel(t)
	m = press(m, runeKey('e'))
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 140, Height: 45}} {
		next, _ := m.Update(size)
		base := next.(Model)
		for name, view := range map[string]Model{
			"response": base, "history": step(base, "H"), "manual": step(base, "m"), "auth": step(base, "m", "A"),
			"find": step(base, "/"), "capture": step(base, "J", "="), "settings": gotoInfoSection(base, infoSettings), "help": step(base, "?"),
		} {
			w, h := lipgloss.Size(view.View())
			if w > size.Width || h > size.Height {
				t.Errorf("%s at %dx%d is %dx%d", name, size.Width, size.Height, w, h)
			}
		}
	}
}

func TestQuitAfterSavingRequest(t *testing.T) {
	m, _ := collectionModel(t)
	m = step(selectRow(t, m, "Pay"), "m", "p")
	m = step(typeText(m, "/a"), "enter", "s")
	m = step(typeText(m, "two"), "enter", "enter", "enter")
	selectRow(t, m, "two")
	if m = step(m, "q"); !m.Quitting {
		t.Error("q does nothing after saving a request")
	}
}

func TestDisableAddedParameter(t *testing.T) {
	for _, mode := range []string{"m", "t"} {
		m := endpointWithParamsModel(t)
		m = step(m, mode)
		added := func() []storage.CustomParameter {
			if mode == "m" {
				return m.Manual.Params
			}
			return m.TryIt.CustomParams
		}
		if mode == "t" {
			for range sortedParameters(m.TryIt.Endpoint.Operation.Parameters) {
				m = step(m, "j")
			}
		}
		m = step(typeText(step(m, "i"), "q"), "tab")
		m = step(typeText(m, "1"), "enter", "k", "j")
		if len(added()) != 1 || !added()[0].Enabled {
			t.Fatalf("%s: %+v", mode, added())
		}
		for _, want := range []bool{false, true} {
			// Adding may leave the cursor on the add row.
			if mode == "m" {
				m.Manual.ParamCursor = 0
			} else {
				m.TryIt.ParamCursor = len(sortedParameters(m.TryIt.Endpoint.Operation.Parameters))
			}
			if m = step(m, " "); added()[0].Enabled != want {
				t.Errorf("%s: enabled is not %v", mode, want)
			}
		}
	}
}

func TestDeleteEnvironmentAsks(t *testing.T) {
	m := modelWithStore(t)
	m.Store.AddEnvironment("dev")
	m.Store.AddEnvironment("prod")
	m = step(m, ",")
	for m.Info.Section != infoEnvironments {
		m = step(m, "tab")
	}
	m = step(m, "j", "x")
	if !strings.Contains(screen(m), "Delete the environment prod with its variables? y / n") {
		t.Errorf("no question:\n%s", screen(m))
	}
	m = step(m, "tab", "esc")
	if !m.ShowInfo || m.Info.Section != infoEnvironments || len(m.Store.LoadEnvironments().Environments) != 2 {
		t.Fatal("esc does not just cancel the question")
	}
	m = step(m, "x", "y")
	if envs := m.Store.LoadEnvironments().Environments; len(envs) != 1 || envs[0].Name != "dev" {
		t.Errorf("%+v", envs)
	}
}

func TestEditedRowsHaveOneArrow(t *testing.T) {
	m := endpointWithParamsModel(t)
	m.Store = modelWithStore(t).Store
	m.Store.AddEnvironment("dev")
	env := step(m, ",")
	for env.Info.Section != infoEnvironments {
		env = step(env, "tab")
	}
	for name, m := range map[string]Model{
		"new environment":    step(env, "o"),
		"new variable":       step(env, "i", "i"),
		"parameter":          step(m, "t", "i"),
		"manual parameter":   step(m, "m", "i"),
		"header":             step(m, "m", "k", "i"),
		"header of endpoint": step(m, "t", "k", "i"),
	} {
		if out := screen(m); !m.isEditingText() || strings.Contains(out, "> >") {
			t.Errorf("%s:\n%s", name, out)
		}
	}
}

func TestTypingQInHeader(t *testing.T) {
	for _, mode := range []string{"m", "t"} {
		m := step(endpointWithParamsModel(t), mode, "k", "i", "X", "q")
		if m.Quitting || !strings.Contains(screen(m), "Xq") {
			t.Errorf("%s: q quits while a header is typed", mode)
		}
		if m = step(m, "esc", "q"); !m.Quitting {
			t.Errorf("%s: q does not quit afterwards", mode)
		}
	}
}

// After a request, the panel shows the response; keys lead back to the form.
func TestReturnFromResponseToForm(t *testing.T) {
	for _, mode := range []string{"t", "m"} {
		for _, body := range []bool{false, true} {
			for _, height := range []int{24, 50} {
				name := fmt.Sprintf("%s, body %v, height %d", mode, body, height)
				m := step(firstEndpointModel(t), mode)
				m.Width, m.Height = 120, height
				if mode == "m" {
					m = step(m, "m") // POST
				}
				for i := 0; body && !m.TryIt.BodyFocused && !m.Manual.BodyFocused; i++ {
					if m = step(m, "j"); i > 30 {
						t.Fatalf("%s: no body", name)
					}
				}
				atTop := func(m Model) bool { return strings.Contains(screen(m), "(p)") }
				response := &request.Response{Status: 200, Body: strings.Repeat("line\n", 60)}
				m, _ = m.applyResponse(responseMsg{response: response, owner: m.viewerOwner()})
				if out := screen(m); !strings.Contains(out, "RESPONSE 200") {
					t.Errorf("%s: no response:\n%s", name, out)
				}
				if !atTop(step(m, "g")) {
					t.Errorf("%s: g does not lead to the top:\n%s", name, screen(step(m, "g")))
				}
				back := m
				for range 120 {
					back = step(back, "k")
				}
				if back = step(back, "g"); !atTop(back) {
					t.Errorf("%s: no way up with k", name)
				}
				if !body {
					if m = step(m, "k"); strings.Contains(strings.Split(screen(m), "\n")[4], "RESPONSE") {
						t.Errorf("%s: k stays at the response", name)
					}
					if m = step(m, "J"); !strings.Contains(screen(m), "RESPONSE 200") {
						t.Errorf("%s: J does not lead to the response", name)
					}
				}
			}
		}
	}
}

// Moving through a form stops at both ends instead of going round.
func TestFormNavigationStopsAtTheEnds(t *testing.T) {
	for _, mode := range []string{"t", "m"} {
		for _, keys := range [][2]string{{"k", "j"}, {"up", "down"}} {
			m := step(endpointWithParamsModel(t), mode)
			// Two headers and the row to add one.
			for _, name := range []string{"A", "B"} {
				m = step(m, "k", "i", name, "enter", "tab")
			}
			position := func(m Model) string {
				if mode == "m" {
					return fmt.Sprint(m.Manual.HeaderTable.Focused, m.Manual.HeaderTable.Cursor, m.Manual.ParamCursor)
				}
				return fmt.Sprint(m.TryIt.HeaderTable.Focused, m.TryIt.HeaderTable.Cursor, m.TryIt.ParamCursor)
			}
			var up []string
			for range 5 {
				m = step(m, keys[0])
				up = append(up, position(m))
			}
			if want := []string{"true 2 0", "true 1 0", "true 0 0", "true 0 0", "true 0 0"}; !slices.Equal(up, want) {
				t.Errorf("%s %s: %q", mode, keys[0], up)
			}
			for range 10 {
				m = step(m, keys[1])
			}
			end := position(m)
			if m = step(m, keys[1]); position(m) != end || strings.HasPrefix(end, "true") {
				t.Errorf("%s %s: from %s to %s", mode, keys[1], end, position(m))
			}
		}
	}
}
