package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/valVK/tuiagger/internal/storage"
)

func TestInsertModeStartsAtEitherEndAndEscKeepsTheText(t *testing.T) {
	form := func(keys ...string) func(*testing.T) Model {
		return func(t *testing.T) Model {
			m := step(modelWithStore(t), "m", "p")
			m = step(typeText(m, "/x"), "enter")
			return step(m, keys...)
		}
	}
	params := func(m Model) storage.CustomParameter { return m.Manual.Params[0] }
	for name, c := range map[string]struct {
		open  func(*testing.T) Model // with "old" in the selected field
		input func(Model) textinput.Model
		saved func(Model) string
	}{
		"parameter": {
			func(t *testing.T) Model { return step(typeText(form("o")(t), "old"), "esc") },
			func(m Model) textinput.Model { return m.Manual.HeaderTable.NameInput },
			func(m Model) string { return params(m).Name },
		},
		"header": {
			func(t *testing.T) Model { return step(typeText(form("k", "o")(t), "old"), "esc") },
			func(m Model) textinput.Model { return m.Manual.HeaderTable.NameInput },
			func(m Model) string { return params(m).Name },
		},
		"credential": {
			func(t *testing.T) Model {
				m := modelWithStore(t)
				m.Store.SetCredential(authSchemeNames(m.Spec)[0], "old")
				return gotoInfoSection(m, infoAuth)
			},
			func(m Model) textinput.Model { return m.Info.Auth.Input },
			func(m Model) string { return m.Store.LoadAuth().Credentials[authSchemeNames(m.Spec)[0]] },
		},
		"variable": {
			func(t *testing.T) Model {
				m := modelWithStore(t)
				m.Store.AddEnvironment("dev")
				m.Store.SetEnvironmentVariable("dev", "old", "1")
				return step(gotoInfoSection(m, infoEnvironments), "i")
			},
			func(m Model) textinput.Model { return m.Info.Environments.KeyInput },
			func(m Model) string {
				return strings.Join(sortedVarKeys(m.Store.LoadEnvironments().Environments[0].Variables), ",")
			},
		},
	} {
		for key, want := range map[string]string{"i": "Xold", "a": "oldX"} {
			t.Run(name+" "+key, func(t *testing.T) {
				m := step(c.open(t), key)
				if !m.inInsertMode() || !strings.Contains(stripANSI(m.View()), "-- INSERT --") {
					t.Fatal("not in insert mode")
				}
				m = typeText(m, "X")
				if got := c.input(m).Value(); got != want {
					t.Errorf("typed %q, want %q", got, want)
				}
				// Every command key is text here.
				m = step(typeText(m, "dDfFCxoeiat,/ "), "ctrl+u")
				before := c.input(m).Position()
				for _, removed := range []tea.KeyType{tea.KeyCtrlA, tea.KeyCtrlE, tea.KeyCtrlK} {
					next, _ := m.Update(tea.KeyMsg{Type: removed})
					m = next.(Model)
				}
				if c.input(m).Position() != before {
					t.Error("a shell-style key moved the cursor")
				}
				if !m.inInsertMode() {
					t.Fatal("a letter left insert mode")
				}
				m = step(typeText(m, "new"), "esc")
				if got := c.saved(m); m.inInsertMode() || !strings.HasPrefix(got, "new") {
					t.Errorf("Esc kept %q", got)
				}
			})
		}
	}
}

func TestNewRowWithoutNameIsDropped(t *testing.T) {
	for _, keys := range [][]string{{"o", "esc"}, {"k", "o", "esc"}} {
		m := step(step(modelWithStore(t), "m"), keys...)
		if m.inInsertMode() || len(m.Manual.Params) != 0 {
			t.Errorf("%v: %+v", keys, m.Manual.Params)
		}
	}
}

func TestKeysBelongToTheFocusedPanel(t *testing.T) {
	m := modelWithStore(t)
	m.Width, m.Height = 140, 40
	m.Store.AddCustomTag(storage.CustomTag{Name: "mine"})
	m = m.refreshSavedRequests()
	for i, item := range m.FlatList {
		if item.TagName == "mine" {
			m.LeftIndex = i
		}
	}
	right := step(m, "l")
	for _, key := range []string{"x", "R", "o", "-", "+"} {
		got := step(right, key)
		if got.DeleteConfirm != nil || got.Mode != ModeBrowse || len(got.FlatList) != len(m.FlatList) || got.LeftIndex != m.LeftIndex {
			t.Errorf("%s in the right panel acts on the list", key)
		}
	}
	if got := step(m, "x"); got.DeleteConfirm == nil {
		t.Error("x does not delete in the list")
	}
	if got := step(m, "/"); !got.Search.Typing {
		t.Error("/ does not find endpoints in the list")
	}

	login, _ := loginModel(t)
	login = press(login, runeKey('e'))
	if login.ActivePanel != PanelRight {
		t.Error("the response is not focused after executing")
	}
	if got := step(login, "/"); got.Viewer.Prompt != promptSearch {
		t.Error("/ does not search the response in the right panel")
	}
	if got := step(login, "h", "v", "J"); got.Viewer.Selecting || got.Viewer.Cursor != login.Viewer.Cursor {
		t.Error("response keys work in the list")
	}
}

func TestFormKeysWorkInEverySection(t *testing.T) {
	for _, form := range []string{"t", "m"} {
		base := step(endpointWithBodyModel(t).WithServices(nil, newTestStore(t)), form)
		if form == "m" {
			base = step(base, "m", "p") // POST has a body
			base = step(typeText(base, "/x"), "enter")
		}
		body := base
		for i := 0; i < 20 && !body.TryIt.BodyFocused && !body.Manual.BodyFocused; i++ {
			body = step(body, "j")
		}
		for section, m := range map[string]Model{"parameters": base, "headers": step(base, "g", "k"), "body": body} {
			if got := step(m, "p"); !got.TryIt.EditingPath && !got.Manual.EditingPath {
				t.Errorf("%s, %s: p does not edit the path", form, section)
			}
			if _, cmd := m.Update(runeKey('e')); cmd == nil {
				t.Errorf("%s, %s: e does not execute", form, section)
			}
			if got := step(m, "m"); got.TryIt.OverrideMethod == m.TryIt.OverrideMethod && got.Manual.Method == m.Manual.Method {
				t.Errorf("%s, %s: m does not change the method", form, section)
			}
		}
	}
}

func TestRemovedKeysDoNothing(t *testing.T) {
	login, _ := loginModel(t)
	login = press(login, runeKey('e'))
	contexts := map[string]Model{
		"left": sizedModel(t), "right": login, "form": step(login, "t"), "builder": step(login, "m"),
		"environments": gotoInfoSection(modelWithStore(t), infoEnvironments),
	}
	for name, m := range contexts {
		for _, key := range []string{"D", "d", "f", "F", "C"} {
			before := screen(m)
			next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
			if cmd != nil || screen(next.(Model)) != before {
				t.Errorf("%s: %s does something", name, key)
			}
		}
	}
}

func TestStoredThingsAreDeletedAfterAQuestion(t *testing.T) {
	m := modelWithStore(t)
	m.Store.AddEnvironment("dev")
	m.Store.SetEnvironmentVariable("dev", "key", "1")
	m = step(gotoInfoSection(m, infoEnvironments), "i", "x")
	if !strings.Contains(stripANSI(m.View()), "Delete the variable key? y / n") {
		t.Error("no question for a variable")
	}
	if m = step(m, "n"); len(m.Store.LoadEnvironments().Environments[0].Variables) != 1 {
		t.Error("n deleted the variable")
	}

	h, result := historyState{Entries: make([]storage.HistoryEntry, 2)}.Update("x")
	if result != historyNone || len(h.Entries) != 2 {
		t.Error("a history entry is removed without a question")
	}
	if h, result = h.Update("y"); result != historyRemoved || len(h.Entries) != 1 {
		t.Error("y does not remove the history entry")
	}
}

func TestRenamingAVariableMovesIt(t *testing.T) {
	m := modelWithStore(t)
	m.Store.AddEnvironment("dev")
	m.Store.SetEnvironmentVariable("dev", "key", "1")
	m = step(gotoInfoSection(m, infoEnvironments), "i", "a")
	m = step(typeText(m, "2"), "esc")
	if vars := m.Store.LoadEnvironments().Environments[0].Variables; len(vars) != 1 || vars["key2"] != "1" {
		t.Errorf("%v", vars)
	}
}

func TestInfoPanelSectionsBothWays(t *testing.T) {
	m := step(modelWithStore(t), ",")
	var forward []infoSection
	for range 6 {
		forward = append(forward, m.Info.Section)
		m = step(m, "tab")
	}
	for i := len(forward) - 1; i >= 0; i-- {
		if m = step(m, "shift+tab"); m.Info.Section != forward[i] {
			t.Fatalf("section %v, want %v", m.Info.Section, forward[i])
		}
	}
	if m = step(m, "shift+tab"); m.Info.Section == infoServers {
		t.Error("the first section does not lead back to the last one")
	}
}

func TestInfoPanelIsOneList(t *testing.T) {
	m := modelWithStore(t)
	m.Store.AddEnvironment("dev")
	m.Store.AddEnvironment("prod")
	m.Width, m.Height = 100, 24
	m = step(m, ",", "g")
	type place struct {
		section infoSection
		row     int
	}
	at := func() place {
		cursor, _ := m.infoCursor(m.Info.Section)
		return place{m.Info.Section, *cursor}
	}
	rows := 0
	for _, s := range m.infoSections() {
		_, n := m.infoCursor(s)
		rows += max(n, 1)
	}
	down := []place{at()}
	for range rows - 1 {
		m = step(m, "j")
		if at() == down[len(down)-1] {
			t.Fatalf("stuck at %+v", at())
		}
		if m.Info.Section != infoProblems && !strings.Contains(screen(m), "> ") {
			t.Fatalf("the selected row %+v is out of sight:\n%s", at(), screen(m))
		}
		down = append(down, at())
	}
	last := at()
	if m = step(m, "j"); at() != last {
		t.Error("j goes on after the last row")
	}
	for i := len(down) - 2; i >= 0; i-- {
		if m = step(m, "k"); at() != down[i] {
			t.Fatalf("up: at %+v, want %+v", at(), down[i])
		}
	}
	if m = step(m, "k"); at() != down[0] {
		t.Error("k goes on before the first row")
	}
	if m = step(m, "G"); at() != last {
		t.Errorf("G goes to %+v, want %+v", at(), last)
	}

	// The variables of an environment are a list of their own.
	m = step(gotoInfoSection(step(m, "g"), infoEnvironments), "i", "j", "j", "j")
	if m.Info.Section != infoEnvironments || m.Info.Environments.SubView != envViewEdit {
		t.Error("j leaves the variables")
	}
}

func TestInfoPanelHint(t *testing.T) {
	for width, want := range map[int]string{60: "(,)", 120: "Info panel (,)", 200: "Info panel (,)"} {
		m := sizedModel(t)
		m.Width = width
		out := stripANSI(m.View())
		if !strings.Contains(out, want) {
			t.Errorf("width %d: no %q", width, want)
		}
		for _, line := range strings.Split(out, "\n") {
			if ansi.StringWidth(line) > width {
				t.Fatalf("width %d: line too long: %q", width, line)
			}
		}
	}
}
