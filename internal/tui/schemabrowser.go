package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/openapi"
)

// schemaTextWidth fits next to the names on an 80-column terminal.
const schemaTextWidth = 52

// schemaBrowserState backs the 'S' overlay listing the spec's component
// schemas: names on the left, the selected one's outline on the right.
type schemaBrowserState struct {
	Schemas map[string]*openapi.Schema
	Names   []string
	Cursor  int
	Scroll  int

	Filtering bool
	Filter    textinput.Model
}

func newSchemaBrowserState(c *openapi.Components) schemaBrowserState {
	s := schemaBrowserState{Filter: newTextInput()}
	s.Filter.Prompt = "/ "
	if c != nil {
		s.Schemas, s.Names = c.Schemas, c.SchemaOrder
	}
	return s
}

func (s schemaBrowserState) visible() []string {
	terms := strings.Fields(strings.ToLower(s.Filter.Value()))
	var out []string
	for _, name := range s.Names {
		if matchesAll(terms, name) {
			out = append(out, name)
		}
	}
	return out
}

// Update handles a key and reports whether the overlay should close.
func (s schemaBrowserState) Update(msg tea.KeyMsg, height int) (schemaBrowserState, bool, tea.Cmd) {
	key := msg.String()
	move := func(to int) {
		s.Cursor = max(0, min(to, len(s.visible())-1))
		s.Scroll = 0
	}
	scroll := func(to int) {
		s.Scroll = max(0, min(to, len(s.outline())-max(height-4, 1)))
	}

	if s.Filtering {
		switch key {
		case "esc":
			s.Filter.SetValue("")
			fallthrough
		case "enter":
			s.Filtering = false
			s.Filter.Blur()
			move(s.Cursor)
			return s, false, nil
		case "up":
			move(s.Cursor - 1)
			return s, false, nil
		case "down":
			move(s.Cursor + 1)
			return s, false, nil
		}
		var cmd tea.Cmd
		s.Filter, cmd = s.Filter.Update(msg)
		move(0)
		return s, false, cmd
	}

	switch key {
	case "S", "esc":
		return s, true, nil
	case "/":
		s.Filtering = true
		s.Filter.Focus()
	case "j", "down":
		move(s.Cursor + 1)
	case "k", "up":
		move(s.Cursor - 1)
	case "g":
		move(0)
	case "G":
		move(len(s.visible()) - 1)
	case "J":
		scroll(s.Scroll + 1)
	case "K":
		scroll(s.Scroll - 1)
	}
	return s, false, nil
}

// outline is the selected schema's rendered definition.
func (s schemaBrowserState) outline() []string {
	names := s.visible()
	if len(names) == 0 {
		return []string{dimStyle.Render("no schemas")}
	}
	name := names[min(s.Cursor, len(names)-1)]
	schema := s.Schemas[name]
	lines := []string{boldStyle.Render(name)}
	if schema != nil && schema.Description != "" {
		lines = append(lines, renderMarkdown(schema.Description, schemaTextWidth)...)
	}
	lines = append(lines, "")
	for l := range strings.SplitSeq(openapi.FormatSchema(schema, 0), "\n") {
		lines = append(lines, colorizeSchemaLine(l))
	}
	return lines
}

func (s schemaBrowserState) View(height, width int) string {
	inner := max(width-4, 20)
	listWidth := max(inner*30/100, 16)
	rows := max(height-4, 1)

	names := s.visible()
	title := boldStyle.Render("SCHEMAS") + dimStyle.Render(fmt.Sprintf(" %d/%d", min(s.Cursor+1, len(names)), len(names)))
	if s.Filtering || s.Filter.Value() != "" {
		title += "  " + inputView(s.Filter, max(inner-lipgloss.Width(title)-2, 10))
	}
	title += dimStyle.Render("  j/k: move  J/K: scroll  /: filter  Esc: close")

	start := max(0, min(s.Cursor-rows/2, len(names)-rows))
	var left []string
	for i := start; i < len(names) && len(left) < rows; i++ {
		line := "  " + truncate(names[i], listWidth-3)
		if i == s.Cursor {
			line = cyanStyle.Bold(true).Render("> " + truncate(names[i], listWidth-3))
		}
		left = append(left, line)
	}
	outline := s.outline()
	right := clipLines(outline[min(s.Scroll, len(outline)-1):], inner-listWidth)
	if len(right) > rows {
		right = right[:rows]
	}

	body := lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(listWidth).Render(strings.Join(left, "\n")),
		strings.Join(right, "\n"))
	return lipgloss.NewStyle().
		Width(width-2).
		Height(height).
		Padding(0, 1).
		BorderStyle(lipgloss.DoubleBorder()).
		BorderForeground(activeBorderColor).
		Render(clipLines([]string{title}, inner)[0] + "\n" + dimStyle.Render(strings.Repeat("─", inner)) + "\n" + body)
}
