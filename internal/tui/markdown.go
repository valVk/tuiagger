package tui

import (
	"html"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/valVK/tuiagger/internal/request"
)

// Descriptions in OpenAPI are CommonMark with some HTML mixed in. This
// renders the parts that matter in a terminal; everything else stays
// readable as plain text.

var (
	mdBreakTag  = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|li|tr|h[1-6]|ul|ol|table|blockquote)>`)
	mdItemTag   = regexp.MustCompile(`(?i)<li(\s[^>]*)?>`)
	mdHidden    = regexp.MustCompile(`(?is)<(style|script)(\s[^>]*)?>.*?</(style|script)>|<!--.*?-->`)
	mdTag       = regexp.MustCompile(`(?i)</?(a|abbr|b|blockquote|body|center|code|dd|details|div|dl|dt|em|font|h[1-6]|head|hr|html|i|img|kbd|li|ol|p|pre|small|span|strong|sub|summary|sup|table|tbody|td|th|thead|title|tr|u|ul)(\s[^<>]*)?/?>`)
	mdHeading   = regexp.MustCompile(`^#{1,6}\s+(.*?)\s*#*$`)
	mdListItem  = regexp.MustCompile(`^(\s*)([-*+]|\d{1,3}[.)])\s+(.*)$`)
	mdRule      = regexp.MustCompile(`^\s*([-*_])(\s*[-*_]){2,}\s*$`)
	mdTableRule = regexp.MustCompile(`^\s*\|?[\s:|-]*-[\s:|-]*$`)
	mdInline    = regexp.MustCompile("(`+)(.+?)(`+)" +
		`|!?\[([^\]]*)\]\(([^)\s]+)[^)]*\)` +
		`|\*\*(\S|\S.*?\S)\*\*|\b__(\S|\S.*?\S)__\b` +
		`|\*(\S|\S.*?\S)\*|\b_(\S|\S.*?\S)_\b`)
)

// renderMarkdown formats text to lines of at most width columns.
func renderMarkdown(text string, width int) []string {
	width = max(width, 10)
	text = mdHidden.ReplaceAllString(strings.ReplaceAll(text, "\r\n", "\n"), "")

	var lines []string
	blank := func() {
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
	}
	fence := ""
	source := strings.Split(text, "\n")
	for i := 0; i < len(source); i++ {
		line := source[i]
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
				continue
			}
			lines = append(lines, "  "+cyanStyle.Render(ansi.Truncate(request.Printable(line), width-2, "..")))
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		if strings.HasPrefix(trimmed, "|") && i+1 < len(source) && mdTableRule.MatchString(source[i+1]) && strings.Contains(source[i+1], "|") {
			end := i + 2
			for end < len(source) && strings.HasPrefix(strings.TrimSpace(source[end]), "|") {
				end++
			}
			lines = append(lines, renderTable(append([]string{line}, source[i+2:end]...), width)...)
			i = end - 1
			continue
		}
		line = mdItemTag.ReplaceAllString(line, "\n- ")
		line = mdBreakTag.ReplaceAllString(line, "\n")
		for j, part := range strings.Split(line, "\n") {
			if strings.TrimSpace(part) == "" {
				if j == 0 && trimmed == "" {
					blank()
				}
				continue
			}
			lines = append(lines, renderBlockLine(part, width)...)
		}
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func renderBlockLine(line string, width int) []string {
	if strings.TrimSpace(mdTag.ReplaceAllString(line, "")) == "" {
		return nil
	}
	if mdRule.MatchString(line) {
		return []string{dimStyle.Render(strings.Repeat("─", width))}
	}
	if m := mdHeading.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
		return wrapSpans(inlineSpans(m[1], boldStyle), "", "", width)
	}
	if m := mdListItem.FindStringSubmatch(line); m != nil {
		marker := m[2]
		if strings.ContainsAny(marker, "*+") {
			marker = "-"
		}
		indent := strings.Repeat(" ", min(len(m[1]), 8))
		return wrapSpans(inlineSpans(m[3], dimStyle), indent+marker+" ", indent+strings.Repeat(" ", len(marker)+1), width)
	}
	if rest, ok := strings.CutPrefix(strings.TrimSpace(line), ">"); ok {
		return wrapSpans(inlineSpans(rest, dimStyle), "| ", "| ", width)
	}
	return wrapSpans(inlineSpans(line, dimStyle), "", "", width)
}

type span struct {
	text  string
	style lipgloss.Style
}

// inlineSpans splits a line into styled pieces; base styles plain text.
func inlineSpans(line string, base lipgloss.Style) []span {
	var spans []span
	plain := func(s string) {
		s = request.Printable(html.UnescapeString(mdTag.ReplaceAllString(s, "")))
		if s != "" {
			spans = append(spans, span{s, base})
		}
	}
	last := 0
	for _, loc := range mdInline.FindAllStringSubmatchIndex(line, -1) {
		group := func(n int) string {
			if loc[2*n] < 0 {
				return ""
			}
			return line[loc[2*n]:loc[2*n+1]]
		}
		plain(line[last:loc[0]])
		last = loc[1]
		switch {
		case group(2) != "":
			spans = append(spans, span{request.Printable(strings.TrimSpace(group(2))), cyanStyle})
		case group(5) != "":
			label, target := group(4), group(5)
			plain(label)
			if label != target && !strings.HasPrefix(target, "#") {
				if label != "" {
					plain(" ")
				}
				spans = append(spans, span{"(" + request.Printable(target) + ")", cyanStyle})
			}
		default:
			emphasized := group(6) + group(7) + group(8) + group(9)
			spans = append(spans, inlineSpans(emphasized, boldStyle)...)
		}
	}
	plain(line[last:])
	return spans
}

// wrapSpans lays spans out word by word. Every word is styled on its own, so
// no style is left open at a line's end.
func wrapSpans(spans []span, first, next string, width int) []string {
	var lines []string
	var line strings.Builder
	line.WriteString(dimStyle.Render(first))
	used, empty := ansi.StringWidth(first), true
	newLine := func() {
		lines = append(lines, line.String())
		line.Reset()
		line.WriteString(dimStyle.Render(next))
		used, empty = ansi.StringWidth(next), true
	}
	space := false
	for _, s := range spans {
		for i, word := range strings.Split(strings.ReplaceAll(s.text, "\n", " "), " ") {
			if i > 0 {
				space = true
			}
			if word == "" {
				continue
			}
			size := ansi.StringWidth(word)
			gap := 0
			if space && !empty {
				gap = 1
			}
			if !empty && used+gap+size > width {
				newLine()
				gap = 0
			}
			for size > width-used && size > 1 { // longer than a whole line
				head := ansi.Truncate(word, max(width-used, 1), "")
				if head == "" {
					break
				}
				line.WriteString(s.style.Render(head))
				word = strings.TrimPrefix(word, head)
				size = ansi.StringWidth(word)
				newLine()
			}
			if gap > 0 {
				line.WriteString(" ")
			}
			if word != "" {
				line.WriteString(s.style.Render(word))
				empty = false
			}
			used += gap + size
			space = false
		}
	}
	if !empty {
		lines = append(lines, line.String())
	}
	return lines
}

// renderTable aligns a table's columns; rows[0] is the header.
func renderTable(rows []string, width int) []string {
	var cells [][]string
	var widths []int
	for _, row := range rows {
		row = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(row), "|"), "|")
		var out []string
		for i, cell := range strings.Split(row, "|") {
			var text strings.Builder
			for _, s := range inlineSpans(strings.TrimSpace(cell), dimStyle) {
				text.WriteString(s.text)
			}
			out = append(out, text.String())
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], ansi.StringWidth(text.String()))
		}
		cells = append(cells, out)
	}
	var lines []string
	for i, row := range cells {
		var line strings.Builder
		for j, cell := range row {
			line.WriteString(padRight(cell, widths[j]+2))
		}
		style := dimStyle
		if i == 0 {
			style = boldStyle
		}
		lines = append(lines, style.Render(ansi.Truncate(strings.TrimRight(line.String(), " "), width, "..")))
	}
	return lines
}
