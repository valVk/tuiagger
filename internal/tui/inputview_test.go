package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/x/ansi"
)

func TestInputViewFollowsTheCursor(t *testing.T) {
	input := textinput.New()
	input.Prompt = "/ "
	input.Focus()
	value := "START" + strings.Repeat("abcdefghij", 30) + "END"
	input.SetValue(value)

	show := func(pos int) string {
		input.SetCursor(pos)
		view := stripANSI(inputView(input, 30))
		if w := ansi.StringWidth(view); w != 30 {
			t.Errorf("cursor at %d: width %d, want 30: %q", pos, w, view)
		}
		return view
	}
	if view := show(0); !strings.HasPrefix(view, "/ START") || !strings.HasSuffix(view, "…") {
		t.Errorf("start: %q", view)
	}
	if view := show(len(value)); !strings.HasPrefix(view, "/ …") || !strings.HasSuffix(view, "END ") {
		t.Errorf("end: %q", view)
	}
	if view := show(150); strings.Count(view, "…") != 2 {
		t.Errorf("middle: %q", view)
	}

	input.SetValue("short")
	if view := stripANSI(inputView(input, 30)); view != "/ short " {
		t.Errorf("a short value should be shown as it is, got %q", view)
	}
	for width := -3; width < 8; width++ {
		input.SetValue(value)
		inputView(input, width) // must not panic
	}
}

// A token longer than the panel used to run off its edge, cursor included.
func TestLongValuesCanBeEdited(t *testing.T) {
	token := strings.Repeat("eyJhbGciOiJSUzI1NiIs", 60) + "TAIL"
	check := func(t *testing.T, m Model, stored func(Model) string) {
		t.Helper()
		if !strings.Contains(stripANSI(m.View()), "TAIL") {
			t.Fatal("the end of the value, where the cursor is, is not visible")
		}
		m = step(m, "backspace")
		if out := stripANSI(m.View()); !strings.Contains(out, "TAI") || strings.Contains(out, "TAIL") {
			t.Error("the deletion is not visible")
		}
		m = step(step(m, "ctrl+u"), "enter")
		if got := stored(m); got != "" {
			t.Errorf("the value should be empty, got %d characters", len(got))
		}
	}

	t.Run("environment", func(t *testing.T) {
		m := modelWithStore(t)
		if err := m.Store.AddEnvironment("dev"); err != nil {
			t.Fatal(err)
		}
		if err := m.Store.SetEnvironmentVariable("dev", "jwt", token); err != nil {
			t.Fatal(err)
		}
		m = gotoInfoSection(m, infoEnvironments)
		m = step(step(step(m, "i"), "a"), "tab")
		check(t, m, func(m Model) string { return m.Store.LoadEnvironments().Environments[0].Variables["jwt"] })
	})
	t.Run("credential", func(t *testing.T) {
		m := modelWithStore(t)
		name := authSchemeNames(m.Spec)[0]
		if err := m.Store.SetCredential(name, token); err != nil {
			t.Fatal(err)
		}
		m = step(gotoInfoSection(m, infoAuth), "enter")
		check(t, m, func(m Model) string { return m.Store.LoadAuth().Credentials[name] })
	})
	t.Run("header", func(t *testing.T) {
		m := step(modelWithStore(t), "m")
		m = step(step(m, "k"), "a")
		m = typeText(m, "Authorization")
		m = typeText(step(m, "tab"), token)
		if !strings.Contains(stripANSI(m.View()), "TAIL") {
			t.Error("the end of a header value is not visible")
		}
	})
	t.Run("parameter", func(t *testing.T) {
		m := step(step(modelWithStore(t), "m"), "i")
		m = typeText(m, "q")
		m = typeText(step(m, "tab"), token)
		if !strings.Contains(stripANSI(m.View()), "TAIL") {
			t.Error("the end of a parameter value is not visible")
		}
	})
}
