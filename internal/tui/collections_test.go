package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

func writeSpec(t *testing.T, name, url string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+" file.json")
	operation := `{"tags":["Orders"],"summary":"` + name + ` list","security":[{"key":[]}],"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"type":"object"}}}}}}`
	text := `{"openapi":"3.0.3","info":{"title":"` + name + `","version":"1"},"servers":[{"url":"` + url + `"},{"url":"` + url + `/second"}],
	 "components":{"securitySchemes":{"key":{"type":"apiKey","in":"header","name":"X-Key"}},"schemas":{"` + name + `Order":{"type":"object"}}},
	 "paths":{"/list":{"get":` + operation + `},"/health":{"get":{"tags":["Ops"],"security":[],"responses":{"200":{"description":"ok"}}}}}}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// collectionModel adds the specs Shop and then Pay, which have the same
// paths on different servers, and gives each its own token.
func collectionModel(t *testing.T) (Model, *string) {
	t.Helper()
	sent := new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*sent = strings.TrimSpace(r.URL.Path + " " + r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"token":"tok-1"}`)
	}))
	t.Cleanup(srv.Close)
	m := specModel(t, srv.Client(), strings.Replace(twoEndpoints, "SERVER", srv.URL, 1))
	for _, name := range []string{"Shop", "Pay"} {
		m = press(m, runeKey('I'))
		m = press(typeText(m, "'"+writeSpec(t, name, srv.URL+"/"+name)+"'"), key("enter"))
		if !strings.Contains(m.Notice, "Added "+name+": 2 operations") {
			t.Fatalf("import of %s: %q", name, m.Notice)
		}
		item := m.selectedItem()
		if item.Type != ItemCollection || item.Collection.Name != name {
			t.Fatalf("%s is not selected: %+v", name, item)
		}
		m = step(m, "A", "right", "right", "tab")
		m = step(typeText(m, name+"-token"), "enter")
	}
	return m, sent
}

// selectRow selects a saved request, a collection, or, as "Shop /list", a
// collection's endpoint.
func selectRow(t *testing.T, m Model, name string) Model {
	t.Helper()
	m.ActivePanel = PanelLeft
	m = step(m, "+")
	for i, item := range m.FlatList {
		endpoint := ""
		if item.Endpoint != nil && item.CollectionID != "" {
			endpoint = m.collection(item.CollectionID).Name + " " + item.Endpoint.Path
		}
		if endpoint == name || (item.SavedRequest != nil && item.SavedRequest.Name == name) || (item.Collection != nil && item.Collection.Name == name) {
			m.LeftIndex = i
			return m
		}
	}
	t.Fatalf("no row %q in\n%s", name, screen(m))
	return m
}

func TestCollectionsHaveTheirOwnAuth(t *testing.T) {
	m, sent := collectionModel(t)
	if !strings.Contains(screen(selectRow(t, m, "Shop /list")), "inherit from Shop (bearer)") {
		t.Error("the origin of the auth is not shown")
	}
	for name, want := range map[string]string{"Shop /list": "/Shop/list Bearer Shop-token", "Pay /list": "/Pay/list Bearer Pay-token", "Pay /health": "/Pay/health"} {
		if m = press(selectRow(t, m, name), runeKey('e')); *sent != want {
			t.Errorf("%s sent %q", name, *sent)
		}
	}

	// Change one, the other keeps its own.
	m = step(selectRow(t, m, "Shop"), "A")
	if !strings.Contains(screen(m), "AUTH OF Shop") {
		t.Fatalf("no form:\n%s", screen(m))
	}
	m = step(typeText(step(m, "tab"), "-q"), "enter")
	if m.Quitting || m.CollectionAuth.Form.Active {
		t.Fatal("typing in the form left it in a wrong state")
	}
	if m = press(selectRow(t, m, "Shop /list"), runeKey('e')); *sent != "/Shop/list Bearer Shop-token-q" {
		t.Errorf("sent %q", *sent)
	}
	if m = press(selectRow(t, m, "Pay /list"), runeKey('e')); *sent != "/Pay/list Bearer Pay-token" {
		t.Errorf("sent %q", *sent)
	}
	if out := screen(selectRow(t, m, "Pay")); strings.Contains(out, "Pay-token") {
		t.Errorf("token shown:\n%s", out)
	}
}

func TestCollectionCaptureWithoutEnvironment(t *testing.T) {
	m, _ := collectionModel(t)
	m = press(selectRow(t, m, "Shop /list"), runeKey('e'))
	m = step(m, "l", "J", "=")
	m = step(typeText(m, "tk"), "enter")
	shop := m.Collections[1]
	if got := m.Store.Collection(shop.ID).Variables["tk"]; got != "tok-1" {
		t.Errorf("captured %q, notice %q", got, m.Notice)
	}
	if _, ok := m.Store.Collection(m.Collections[2].ID).Variables["tk"]; ok {
		t.Error("captured into another collection")
	}
}

func TestSaveIntoCollection(t *testing.T) {
	m, sent := collectionModel(t)
	m = step(selectRow(t, m, "Pay /list"), "m")
	m.Manual.Path = "/new"
	m = step(typeText(step(m, "s"), "fresh"), "tab")
	if out := screen(m); !strings.Contains(out, "← Pay →") || !strings.Contains(out, "Orders") {
		t.Fatalf("collection and folder are not preselected:\n%s", out)
	}
	m = step(m, "tab", "enter")
	if m = press(selectRow(t, m, "fresh"), runeKey('e')); *sent != "/Pay/new Bearer Pay-token" {
		t.Errorf("sent %q", *sent)
	}
	saved := m.Store.LoadSavedRequests().Requests
	if got := saved[len(saved)-1]; got.Name != "fresh" || got.CollectionID != m.Collections[2].ID || got.Tag != "Orders" {
		t.Fatalf("%+v", got)
	}
	// Move it out of its folder into the other collection.
	m = step(selectRow(t, m, "fresh"), "i", "s", "tab", "left", "tab", "enter")
	saved = m.Store.LoadSavedRequests().Requests
	if got := saved[len(saved)-1]; got.CollectionID != m.Collections[1].ID || got.Tag != "" {
		t.Errorf("%+v", got)
	}
}

func TestCollectionRenameDeleteAndNew(t *testing.T) {
	m, _ := collectionModel(t)
	m = step(typeText(step(selectRow(t, m, "Pay"), "R"), "ment q"), "enter")
	if m.Quitting || m.Collections[2].Name != "Payment q" {
		t.Fatalf("%+v", m.Collections)
	}
	m = step(selectRow(t, m, "Payment q"), "x")
	if !strings.Contains(screen(m), "and 0 saved requests?") {
		t.Errorf("no question:\n%s", screen(m))
	}
	if m = step(m, "n"); len(m.Collections) != 3 {
		t.Fatal("deleted without consent")
	}
	if m = step(m, "x", "y"); len(m.Collections) != 2 || len(m.Specs) != 2 {
		t.Errorf("%+v", m.Collections)
	}
	m = step(typeText(step(m, "o"), "Mine"), "enter")
	if item := m.selectedItem(); item.Type != ItemCollection || item.Collection.Name != "Mine" {
		t.Errorf("selected %+v", item)
	}
	// Found by a collection's name too.
	if m = typeText(step(m, "/"), "shop"); m.selectedItem().Endpoint == nil || len(m.FlatList) != 5 {
		t.Errorf("%d rows, selected %+v", len(m.FlatList), m.selectedItem())
	}
}

func TestFailedImportStoresNothing(t *testing.T) {
	m, _ := collectionModel(t)
	good := writeSpec(t, "Third", "http://localhost")
	bad := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(bad, []byte(`{"item":[]}`), 0o600)
	for _, source := range []string{bad, bad + ".missing"} {
		m = press(typeText(step(m, "I"), "'"+good+"' "+source), key("enter"))
		if len(m.Store.LoadSavedRequests().Collections) != 3 || !strings.Contains(m.Notice, filepath.Base(source)) {
			t.Errorf("notice %q", m.Notice)
		}
	}
}

func TestSplitSources(t *testing.T) {
	existing := filepath.Join(t.TempDir(), "a b.json")
	os.WriteFile(existing, nil, 0o600)
	for in, want := range map[string][]string{
		`/a/b\ c.json  '/d e.json'`:    {"/a/b c.json", "/d e.json"},
		`https://x.example/a?b=1&c=2`:  {"https://x.example/a?b=1&c=2"},
		`"C:\My Files\a.json" C:\b.js`: {`C:\My Files\a.json`, `C:\b.js`},
		existing:                       {existing},
	} {
		if got := splitSources(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q", in, got)
		}
	}
}

func TestVariablesSurviveTheEditor(t *testing.T) {
	vars := map[string]string{"a": "1=2", "multi": "x\ny", "quoted": `"q"`, "space": " s ", "empty": ""}
	got, err := parseVariables(variablesHeader + formatVariables(vars))
	if err != nil || !reflect.DeepEqual(got, vars) {
		t.Errorf("%v %q", err, got)
	}
	m, _ := collectionModel(t)
	id := m.Collections[1].ID
	before := m.Store.Collection(id).Variables
	next, _ := m.Update(variablesEditedMsg{id: id, text: "oops"})
	if m = next.(Model); !strings.Contains(m.Notice, "not key=value") || !reflect.DeepEqual(m.Store.Collection(id).Variables, before) {
		t.Errorf("notice %q", m.Notice)
	}
}

func TestCollectionScreensFitNarrowTerminals(t *testing.T) {
	m, _ := collectionModel(t)
	m.Store.UpdateCollection(m.Collections[1].ID, func(c *storage.Collection) { c.Name = strings.Repeat("Long name ", 12) })
	m = m.showCollection(m.Collections[1].ID)
	for _, width := range []int{80, 120} {
		m.Width, m.Height = width, 30
		for _, keys := range [][]string{nil, {"a"}, {"R"}, {"D"}, {"I"}, {"x", "m", "s"}} {
			out := step(m, keys...).View()
			if w, h := lipgloss.Width(out), lipgloss.Height(out); w > width || h > 30 {
				t.Errorf("%v at %d columns is %dx%d", keys, width, w, h)
			}
		}
	}
}

// The same path in two collections keeps its own parameters.
func TestCollectionOverridesAreSeparate(t *testing.T) {
	m, _ := collectionModel(t)
	m = selectRow(t, m, "Shop /list")
	ep := m.selectedItem().Endpoint
	m.Store.SaveEndpointOverride("get", overridePath(ep), storage.EndpointOverride{Body: "shop"})
	if out := screen(m); !strings.Contains(out, "*saved params") {
		t.Errorf("override not shown:\n%s", out)
	}
	if out := screen(selectRow(t, m, "Pay /list")); strings.Contains(out, "*saved params") {
		t.Error("override of another collection shown")
	}
}

func TestCollectionServerSchemasAndUpdate(t *testing.T) {
	m, sent := collectionModel(t)
	m = step(selectRow(t, m, "Shop"), ",", "j", "enter", "esc")
	if m = press(selectRow(t, m, "Shop /list"), runeKey('e')); *sent != "/Shop/second/list Bearer Shop-token" {
		t.Errorf("sent %q", *sent)
	}
	if out := screen(step(m, "S")); !strings.Contains(out, "ShopOrder") {
		t.Errorf("schemas of another spec:\n%s", out)
	}

	source := m.Collections[1].Source
	data, _ := os.ReadFile(source)
	os.WriteFile(source, []byte(strings.ReplaceAll(string(data), "/health", "/status")), 0o600)
	m = press(selectRow(t, m, "Shop"), key("ctrl+r"))
	if !strings.Contains(m.Notice, "Updated Shop") || m.Collections[1].Auth == nil || m.Collections[1].Server != 1 {
		t.Errorf("notice %q, %+v", m.Notice, m.Collections[1])
	}
	selectRow(t, m, "Shop /status")

	os.Remove(source)
	if m = press(selectRow(t, m, "Shop"), key("ctrl+r")); !strings.Contains(m.Notice, "nothing changed") {
		t.Errorf("notice %q", m.Notice)
	}
	selectRow(t, m, "Shop /status")

	// Another start reads the local copies.
	again := New(m.Spec, "").WithServices(m.HTTPClient, m.Store)
	again.Width, again.Height = m.Width, m.Height
	selectRow(t, again, "Shop /status")
	os.WriteFile(m.Store.CollectionSpecPath(m.Collections[1]), []byte("{"), 0o600)
	again = New(m.Spec, "").WithServices(m.HTTPClient, m.Store)
	again.Width, again.Height = m.Width, m.Height
	if out := screen(selectRow(t, again, "Shop")); !strings.Contains(out, "spec not loaded") {
		t.Errorf("a broken spec is not reported:\n%s", out)
	}
}

// The info popup covers every spec of the project.
func TestInfoPopupListsAllSpecs(t *testing.T) {
	sent := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = strings.TrimSpace(r.URL.Path + " " + r.Header.Get("X-Key"))
	}))
	defer srv.Close()
	load := func(path string) *openapi.ParsedSpec {
		data, _ := os.ReadFile(path)
		spec, err := openapi.Parse(data, path)
		if err != nil {
			t.Fatal(err)
		}
		return spec
	}
	hub := writeSpec(t, "Hub", srv.URL+"/Hub")
	store, _ := storage.NewStore(filepath.Dir(hub), t.TempDir())
	m := New(load(hub), "IO").WithServices(srv.Client(), store)
	m.Width, m.Height = 120, 60
	for name, url := range map[string]string{"Deals": srv.URL + "/Deals", "Far": "https://far.example.com"} {
		m = press(typeText(press(m, runeKey('I')), "'"+writeSpec(t, name, url)+"'"), key("enter"))
	}

	// The first spec's credential stands in on its own server only.
	m = step(m, "g", ",", "tab")
	m = step(typeText(step(m, "enter"), "hub-key"), "enter")
	out := screen(m)
	for _, want := range []string{"[IO]  Hub, ", "same as Hub", "not set; the one of Hub is not sent to far.example.com", srv.URL + "/Deals/second"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing in\n%s", want, out)
		}
	}
	m = step(m, "esc")
	if m = press(selectRow(t, m, "Deals /list"), runeKey('e')); sent != "/Deals/list hub-key" {
		t.Errorf("sent %q", sent)
	}

	// The popup opens at the selected spec.
	m = step(m, ",", "tab", "enter")
	m = step(typeText(m, "deals-key"), "enter", "esc")
	if m = press(selectRow(t, m, "Deals /list"), runeKey('e')); sent != "/Deals/list deals-key" {
		t.Errorf("sent %q", sent)
	}
	m = step(m, ",", "j", "enter", "esc")
	if m = press(selectRow(t, m, "Deals /list"), runeKey('e')); sent != "/Deals/second/list deals-key" || m.collection("").Server != 0 {
		t.Errorf("sent %q", sent)
	}

	m.LeftIndex = 0
	m.Info.Auth.Form = oauthFormState{}
	deals := selectRow(t, m, "Deals").selectedItem().CollectionID
	m = m.applyOAuthToken(oauthTokenMsg{scheme: storage.CollectionPath(deals, "key"), token: "t"})
	if m.Notice != "Token stored for key of Deals" || store.LoadAuth().Credentials["key"] != "hub-key" {
		t.Errorf("%q %+v", m.Notice, store.LoadAuth())
	}
	m = step(selectRow(t, m, "Deals"), "x", "y")
	if credentials := store.LoadAuth().Credentials; len(credentials) != 1 {
		t.Errorf("credentials of a deleted collection: %v", credentials)
	}
	if m = m.applyOAuthToken(oauthTokenMsg{scheme: storage.CollectionPath(deals, "key"), token: "t"}); len(store.LoadAuth().Credentials) != 1 {
		t.Error("stored a token for a deleted collection")
	}
}

// Next to others, the first spec is a collection like them.
func TestFirstSpecIsACollection(t *testing.T) {
	m := specModel(t, nil, twoEndpoints)
	if m.FlatList[0].Type != ItemTag {
		t.Fatal("a single spec should not be nested")
	}
	// Selected while the first collection arrives.
	m = step(m, "enter", "j")
	path := m.selectedItem().Endpoint.Path
	m.Store.AddCollection(storage.Collection{Name: "Other"})
	if m = m.refreshSavedRequests(); m.selectedItem().Endpoint == nil || m.selectedItem().Endpoint.Path != path {
		t.Errorf("selection lost: %+v", m.selectedItem())
	}

	m = New(m.Spec, "Proj").WithServices(nil, m.Store)
	m.Width, m.Height = 120, 40
	if len(m.FlatList) != 2 || m.FlatList[0].Type != ItemCollection || m.FlatList[1].Type != ItemCollection {
		t.Fatalf("%+v", m.FlatList)
	}
	if out := screen(m); !strings.Contains(out, "▶ ◆ T (2)") || !strings.Contains(out, "COLLECTION T") {
		t.Errorf("\n%s", out)
	}
	if m = step(m, "enter"); m.FlatList[1].Type != ItemTag || len(m.FlatList) != 3 {
		t.Errorf("not expanded: %+v", m.FlatList)
	}
	if m = step(m, "enter"); len(m.FlatList) != 2 {
		t.Error("not collapsed")
	}

	m = step(typeText(step(m, "/"), "login"), "enter")
	if m.selectedItem().Endpoint == nil || len(m.FlatList) != 3 {
		t.Errorf("search: %+v", m.FlatList)
	}
	if m = step(m, "esc"); m.selectedItem().Endpoint == nil || m.selectedItem().Endpoint.Path != "/login" {
		t.Errorf("search hit not revealed: %+v", m.selectedItem())
	}
	m.LeftIndex = 0
	for _, keys := range [][]string{{"V"}, {"E"}, {"t"}, {"e"}, {"s"}, {"m"}} {
		_ = screen(step(m, keys...))
	}
	m = step(typeText(step(m, "R"), "!"), "enter")
	m = step(typeText(step(m, "A", "right", "right", "tab"), "tok"), "enter")
	m.Store.SaveEndpointOverride("get", "/login", storage.EndpointOverride{Body: "x"})
	m.Store.SetCredential("key", "secret")
	m = New(m.Spec, "Proj").WithServices(nil, m.Store)
	m.Width, m.Height = 120, 40
	if c := m.Collections[0]; c.Name != "T!" || c.Auth == nil || c.Auth.Value != "tok" {
		t.Errorf("%+v", c)
	}
	if m = step(m, "x", "y"); len(m.Collections) != 1 || len(m.FlatList) != 1 || m.FlatList[0].Collection.Name != "Other" {
		t.Fatalf("not deleted: %q %+v", m.Notice, m.FlatList)
	}
	if len(m.Store.LoadOverrides().Endpoints) != 0 || len(m.Store.LoadAuth().Credentials) != 0 {
		t.Error("its overrides and credentials are still there")
	}
	for _, keys := range [][]string{{"i", "enter"}, {"i", "tab"}, {"m", "s"}, {"S"}, {"ctrl+r"}, {"s"}, {"a"}} {
		_ = screen(step(m, keys...))
	}
	// What is left opens without it.
	m = New(nil, "Proj").WithServices(nil, m.Store)
	m.Width, m.Height = 120, 40
	if out := screen(m); len(m.FlatList) != 1 || !strings.Contains(out, "Other (0)") {
		t.Errorf("\n%s", out)
	}
}

// A collection's variables are more specific than the environment's.
func TestCollectionVariablesWin(t *testing.T) {
	m := specModel(t, nil, "servers: [{url: 'http://localhost:{port}', variables: {port: {default: '1'}}}]\npaths: {/x: {get: {responses: {'200': {description: ok}}}}}\n")
	m.Store.AddEnvironment("local")
	m.Store.SetEnvironmentVariable("local", "port", "2")
	m.Store.SetActiveEnvironment("local")
	m.Store.AddCollection(storage.Collection{Name: "Other"})
	m = m.refreshSavedRequests()
	if url := m.baseURL(""); url != "http://localhost:2" {
		t.Errorf("environment: %s", url)
	}
	next, _ := m.Update(variablesEditedMsg{id: "", text: "{{port}}=3"})
	m = next.(Model)
	m.LeftIndex = 0
	if url := m.baseURL(""); url != "http://localhost:3" {
		t.Errorf("collection: %s, %+v", url, m.Collections)
	}
	if out := screen(m); !strings.Contains(out, "instead of the one in local") {
		t.Errorf("\n%s", out)
	}
	if url := m.baseURL(m.Collections[1].ID); url != "http://localhost:2" {
		t.Errorf("another collection: %s", url)
	}
}
