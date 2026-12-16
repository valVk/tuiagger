package tui

import (
	"strings"
	"testing"
)

// TestRenderHelpLinePadsBeforeStyling is a regression test: padRight was
// being applied to the already-styled (ANSI-wrapped) key text, so padRight's
// len() check counted escape-code bytes and any key of ~8+ visible
// characters (e.g. "Ctrl+R") already exceeded helpKeyWidth in raw byte
// length — padRight added zero padding and the description ran straight
// into the key with no gap. Found via visual verification, not a unit test
// failure, which is exactly why this test exists now.
func TestRenderHelpLinePadsBeforeStyling(t *testing.T) {
	line := renderHelpLine(helpLine{keys: "Ctrl+R", desc: "Reload spec"})
	plain := stripANSI(line)
	if !strings.Contains(plain, "Ctrl+R      Reload spec") {
		t.Errorf("expected the key column padded to helpKeyWidth before the description, got %q", plain)
	}
}

func TestRenderHelpLineShortKeyStillPadded(t *testing.T) {
	line := renderHelpLine(helpLine{keys: "q", desc: "Quit"})
	plain := stripANSI(line)
	if !strings.HasPrefix(plain, "q") || !strings.Contains(plain, "Quit") {
		t.Errorf("got %q", plain)
	}
	// The description must start exactly helpKeyWidth characters in.
	if len(plain) < helpKeyWidth || plain[helpKeyWidth:helpKeyWidth+4] != "Quit" {
		t.Errorf("expected description to start at column %d, got %q", helpKeyWidth, plain)
	}
}

// A key documented in the help means the same in the section for all panels.
func TestHelpKeepsOneMeaningPerKey(t *testing.T) {
	want := map[string]string{"x": "elet", "/": "ind", "R": "Rename"}
	for _, section := range helpSections {
		for _, e := range section.entries {
			if part, ok := want[e.keys]; ok && !strings.Contains(e.desc, part) && !strings.Contains(e.desc, "filter") {
				t.Errorf("%s: %s means %q", section.title, e.keys, e.desc)
			}
			if strings.ContainsAny(e.keys, "DdfFC") && len(e.keys) == 1 {
				t.Errorf("%s: %s no longer exists", section.title, e.keys)
			}
		}
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	inEscape := false
	for _, r := range s {
		if r == '\x1b' {
			inEscape = true
			continue
		}
		if inEscape {
			if r == 'm' {
				inEscape = false
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
