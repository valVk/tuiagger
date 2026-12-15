package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRenderMarkdown(t *testing.T) {
	for source, want := range map[string]string{
		"# Title #\ntext":                         "Title\ntext",
		"a **bold** and `x < y` [docs](http://d)": "a bold and x < y docs (http://d)",
		"snake_case_name and 2 * 3 * 4":           "snake_case_name and 2 * 3 * 4",
		"* one\n* two\n  - three":                 "- one\n- two\n  - three",
		"a\n\n\n\nb":                              "a\n\nb",
		"<p>One</p><ul><li>x</li><li>y</li></ul>": "One\n- x\n- y",
		"a &lt;b&gt; List<string> <id>":           "a <b> List<string> <id>",
		"```json\n{\"a\": \"**\"}\n```\nend":      "  {\"a\": \"**\"}\nend",
		"> quote":                                 "| quote",
		"| A | Bee |\n|---|:-:|\n| `1` | 2 |":     "A  Bee\n1  2",
		"x\x1b[31mred":                            "x[31mred",
		"<style>p{}</style>hi":                    "hi",
		"[jump](#there)":                          "jump",
		"":                                        "",
	} {
		if got := ansi.Strip(strings.Join(renderMarkdown(source, 80), "\n")); got != want {
			t.Errorf("%q:\ngot  %q\nwant %q", source, got, want)
		}
	}
}

func TestRenderMarkdownFitsWidth(t *testing.T) {
	text := "- some **bold words that wrap** over `several lines` and a-very-long-word-that-does-not-fit-anywhere-at-all\n\n日本語のテキストは幅が広いのです"
	lines := renderMarkdown(text, 20)
	for _, line := range lines {
		if w := ansi.StringWidth(line); w > 20 {
			t.Errorf("%q is %d wide", ansi.Strip(line), w)
		}
	}
	joined := strings.NewReplacer("\n", "", " ", "").Replace(ansi.Strip(strings.Join(lines, "")))
	for _, want := range []string{"boldwordsthatwrap", "a-very-long-word-that-does-not-fit-anywhere-at-all", "日本語のテキストは幅が広いのです"} {
		if !strings.Contains(joined, want) {
			t.Errorf("%q got lost in %q", want, joined)
		}
	}
}
