package tui

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/valVK/tuiagger/internal/storage"
)

func TestCustomServer(t *testing.T) {
	m, sent := collectionModel(t)
	base := strings.TrimSuffix(m.baseURL(m.Collections[1].ID), "/Shop")
	id := m.Collections[1].ID
	shop := func() *storage.Collection { return m.Store.Collection(id) }
	run := func(want string) {
		t.Helper()
		*sent = ""
		if m = press(selectRow(t, m, "Shop /list"), runeKey('e')); *sent != want {
			t.Errorf("sent %q, want %q", *sent, want)
		}
	}

	m = step(selectRow(t, m, "Shop"), ",", "i")
	if out := screen(m); m.Info.Servers.Editing || !strings.Contains(out, "comes from the spec") {
		t.Errorf("a server of the spec can be edited:\n%s", out)
	}

	// Invalid input is kept until corrected, and letters are only typed.
	m = step(typeText(step(m, "o"), "oxi"), "enter")
	if out := screen(m); !m.Info.Servers.Editing || !strings.Contains(out, "Not saved") || len(shop().Servers) != 0 {
		t.Errorf("invalid URL:\n%s", out)
	}
	m = typeText(step(m, "ctrl+u"), base+"/{where}/")
	m = step(m, "esc")
	if c := shop(); !slices.Equal(c.Servers, []string{base + "/{{where}}"}) || c.CustomServer != c.Servers[0] {
		t.Fatalf("stored %+v", c)
	}
	if out := screen(m); !strings.Contains(out, "added by you") || strings.Count(out, "active") < 3 {
		t.Errorf("servers:\n%s", out)
	}
	m.Store.UpdateCollection(shop().ID, func(c *storage.Collection) { c.Variables = map[string]string{"where": "mine"} })
	m = step(m, "esc").refreshSavedRequests()
	run("/mine/list Bearer Shop-token")

	// It outlives an update of the spec, also one with fewer servers.
	source := shop().Source
	data, _ := os.ReadFile(source)
	os.WriteFile(source, []byte(strings.Replace(string(data), `,{"url":"`+base+`/Shop/second"}`, "", 1)), 0o600)
	m = press(selectRow(t, m, "Shop"), key("ctrl+r"))
	run("/mine/list Bearer Shop-token")

	// Switch to the spec's server and back.
	servers := func(url string) {
		t.Helper()
		m = step(selectRow(t, m, "Shop"), ",")
		m.Info.Servers.Cursor = slices.IndexFunc(m.serverRows(), func(r serverRow) bool { return r.URL == url })
	}
	custom := base + "/{{where}}"
	servers(base + "/Shop")
	m = step(m, "enter", "esc")
	run("/Shop/list Bearer Shop-token")
	servers(custom)
	m = step(m, "enter", "esc")
	run("/mine/list Bearer Shop-token")

	servers(custom)
	m = step(typeText(step(m, "a"), "/v2"), "enter", "esc")
	run("/mine/v2/list Bearer Shop-token")

	servers(custom + "/v2")
	if m = step(m, "x", "n"); len(shop().Servers) != 1 {
		t.Error("deleted without a confirmation")
	}
	if m = step(m, "x", "y", "esc"); len(shop().Servers) != 0 || shop().CustomServer != "" {
		t.Errorf("not deleted: %+v", shop())
	}
	run("/Shop/list Bearer Shop-token")
}

// The selected server also replaces those of single operations, and works
// for a spec that isn't part of a project.
func TestCustomServerWithoutProject(t *testing.T) {
	m := specModel(t, nil, `servers: [{url: 'https://spec.example.com'}]
paths:
  /x: {get: {servers: [{url: 'https://op.example.com'}], responses: {'200': {description: ok}}}}
`)
	m.Width, m.Height = 140, 40
	m = step(m, "enter", "j")
	if out := screen(m); !strings.Contains(out, "op.example.com") {
		t.Fatalf("the operation's server is missing:\n%s", out)
	}
	m = step(typeText(step(m, ",", "o"), "http://localhost:8881"), "enter", "esc")
	m = m.refreshSavedRequests()
	if out := screen(m); m.baseURL("") != "http://localhost:8881" || strings.Contains(out, "op.example.com") || !strings.Contains(out, "localhost:8881") {
		t.Errorf("base URL %q:\n%s", m.baseURL(""), out)
	}
}
