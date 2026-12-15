package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type helpEntry struct{ keys, desc string }

type helpSection struct {
	title   string
	entries []helpEntry
}

// helpSections is the authoritative shortcut inventory for the whole app.
var helpSections = []helpSection{
	{"GLOBAL", []helpEntry{
		{"q", "Quit"},
		{"Ctrl+R", "Reload / update spec"},
		{"i", "Info panel (servers / auth / settings)"},
		{"S", "Browse schemas"},
		{"H", "History of executed requests"},
		{"Esc", "Cancel a running request"},
		{"[", "Toggle left panel width"},
		{"?", "Toggle this help"},
	}},
	{"NAVIGATION", []helpEntry{
		{"h / ←", "Focus left panel"},
		{"l / →", "Focus right panel"},
	}},
	{"LEFT PANEL", []helpEntry{
		{"j / k", "Move up / down"},
		{"Enter", "Expand / collapse"},
		{"g / G", "First / last item"},
		{"c / x", "Collapse / expand all tags"},
		{"f", "Find endpoints (Enter: keep, Esc: clear)"},
		{"R", "Rename custom tag"},
		{"D", "Delete custom tag (asks first)"},
	}},
	{"COLLECTIONS  (left panel)", []helpEntry{
		{"I", "Add OpenAPI specs (paths or URLs)"},
		{"N", "New empty collection"},
		{"a", "Edit the collection's auth"},
		{"s", "Next server of its spec"},
		{"V", "Edit its variables in $EDITOR"},
		{"Ctrl+R", "Update its spec"},
		{"R", "Rename the collection or folder"},
		{"D", "Delete it with its requests (asks first)"},
		{"m", "New request in it"},
	}},
	{"RIGHT PANEL (browse)", []helpEntry{
		{"j / k", "Scroll up / down"},
		{"g", "Scroll to top"},
		{"t", "Enter try-it-out mode"},
		{"e", "Quick execute (uses saved params)"},
		{"m", "New manual request"},
		{"P", "New request from a curl command"},
		{"E", "Edit saved request"},
		{"D", "Delete saved request (asks first)"},
		{"\\", "Toggle request / response tab"},
		{"/", "Cycle response status tabs"},
		{"A", "Cycle the Accept content type"},
		{"< / >", "Edit pre-request / post-response script"},
	}},
	{"TRY IT OUT / MANUAL", []helpEntry{
		{"e", "Execute request (then j / k: back to the form)"},
		{"g", "Back to the top"},
		{"p", "Edit path"},
		{"m", "Cycle HTTP method"},
		{"s", "Save request (manual mode)"},
		{"D", "Delete saved request (asks first)"},
		{"r", "Reset overrides (tryit only)"},
		{"A", "Cycle Accept type (tryit only)"},
		{"< / >", "Edit pre-request / post-response script"},
		{"Esc", "Exit (NORMAL mode only)"},
	}},
	{"PARAMETERS / HEADERS", []helpEntry{
		{"j / k", "Navigate rows"},
		{"i", "Edit value"},
		{"← / →", "Cycle enum values"},
		{"d", "Enable / disable"},
		{"x", "Delete custom param / header"},
		{"c", "Cycle param type (query / path)"},
		{"Tab", "Move to next section"},
	}},
	{"BODY", []helpEntry{
		{"j", "Focus body"},
		{"i", "Edit body (scaffolds JSON if empty)"},
		{"Ctrl+e", "Edit body in $EDITOR"},
		{"c", "Cycle content type"},
		{"x", "Cycle documented examples"},
		{"@path", "Attach a file (multipart / binary)"},
		{"Esc", "Finish editing / leave"},
	}},
	{"RESPONSE BODY", []helpEntry{
		{"J / K", "Scroll down / up"},
		{"j / k", "Also work as J/K while selecting"},
		{"g / G", "Jump to top / bottom"},
		{"v", "Toggle visual selection"},
		{"y", "Yank selection (or full body)"},
		{"F", "Find text, or .path to filter JSON"},
		{"n / N", "Next / previous match"},
		{"=", "Store the value in a variable"},
		{"C", "Yank the curl command"},
		{"$", "Curl for sh / PowerShell / cmd"},
		{"w", "Save the body to a file"},
		{"Esc", "Cancel selection / find"},
	}},
	{"INFO PANEL  (i)", []helpEntry{
		{"Tab", "Switch section"},
		{"j / k", "Navigate items"},
		{"Enter", "Select / edit / activate"},
		{"o", "Get an OAuth token (on an OAuth scheme)"},
		{"Esc", "Close panel"},
	}},
	{"ENVIRONMENTS  (in Info Panel)", []helpEntry{
		{"n", "New environment"},
		{"e", "Edit variables"},
		{"x", "Delete environment (asks first)"},
		{"i", "Add / edit variable"},
		{"Esc", "Back to env list"},
	}},
	{"MANUAL REQUEST  (m)", []helpEntry{
		{"p", "Edit path"},
		{"a", "Edit this request's auth"},
		{"P", "Paste a curl command"},
		{"m", "Cycle HTTP method"},
		{"e", "Execute request"},
		{"s", "Save request (name/tag dialog)"},
		{"D", "Delete the saved request (asks first)"},
		{"Esc", "Close (discards unsaved draft)"},
	}},
	{"SAVE DIALOG  (s)", []helpEntry{
		{"Tab", "Next field"},
		{"← / →", "Choose collection / tag, → at the end: new"},
		{"Enter", "Next field, then save"},
		{"Esc", "Cancel"},
	}},
	{"AUTH FORMS  (a / o)", []helpEntry{
		{"Tab", "Next field (Shift+Tab: previous)"},
		{"← / →", "Choose type / where the key is sent"},
		{"Ctrl+n", "Next OAuth flow"},
		{"Enter", "Save / request the token"},
		{"Esc", "Cancel"},
	}},
	{"HISTORY  (H)", []helpEntry{
		{"j / k", "Navigate requests"},
		{"g / G", "First / last"},
		{"Enter", "Open in the request builder"},
		{"x", "Remove from the history"},
		{"H / Esc", "Close"},
	}},
	{"SCHEMAS  (S)", []helpEntry{
		{"j / k", "Navigate schemas"},
		{"g / G", "First / last"},
		{"J / K", "Scroll the definition"},
		{"f", "Filter by name"},
		{"S / Esc", "Close"},
	}},
}

type helpLine struct {
	isHeader bool
	isSpacer bool
	keys     string
	desc     string
	title    string
}

func flattenHelpSections(sections []helpSection) []helpLine {
	var lines []helpLine
	for _, s := range sections {
		lines = append(lines, helpLine{isHeader: true, title: s.title})
		for _, e := range s.entries {
			lines = append(lines, helpLine{keys: e.keys, desc: e.desc})
		}
		lines = append(lines, helpLine{isSpacer: true})
	}
	return lines
}

// helpColumns lays the sections out in two columns, or in one if two don't
// fit.
func helpColumns(width int) (left, right []helpLine) {
	if width-4 < 2*(helpKeyWidth+helpDescWidth)+helpColGap {
		return flattenHelpSections(helpSections), nil
	}
	mid := (len(helpSections) + 1) / 2
	return flattenHelpSections(helpSections[:mid]), flattenHelpSections(helpSections[mid:])
}

func helpMaxScroll(width, viewHeight int) int {
	left, right := helpColumns(width)
	return max(len(left)-viewHeight, len(right)-viewHeight, 0)
}

// helpPopupState backs the '?' overlay. A nested widget the root Model
// dispatches into once ShowHelp is true (ShowHelp itself stays root-level,
// same as InfoPopup's ShowInfo) — see infopopup.go's doc comment on why
// "is this popup open at all" and "the popup's own state" are kept
// separate.
type helpPopupState struct {
	Scroll int
}

// Update moves the scroll position, or reports that '?'/Esc should close
// the popup — ShowHelp is root-owned, so this can't just clear it itself
// (same "report the change" shape as serversPanelState.Update).
func (h helpPopupState) Update(key string, maxScroll int) (next helpPopupState, closePopup bool) {
	next = h
	switch key {
	case "?", "esc":
		return next, true
	case "j", "down":
		next.Scroll = min(next.Scroll+1, maxScroll)
	case "k", "up":
		next.Scroll = max(next.Scroll-1, 0)
	case "G":
		next.Scroll = maxScroll
	case "g":
		next.Scroll = 0
	}
	return next, false
}

func (m Model) handleHelpKey(key string) (tea.Model, tea.Cmd) {
	viewHeight := max(max(m.Height-8, 10)-1, 1) // matches View's viewHeight below
	var closePopup bool
	m.Help, closePopup = m.Help.Update(key, helpMaxScroll(m.Width, viewHeight))
	if closePopup {
		m.ShowHelp = false
	}
	return m, nil
}

const (
	helpKeyWidth  = 12
	helpDescWidth = 40
	helpColGap    = 4
)

func renderHelpLine(l helpLine) string {
	if l.isSpacer {
		return ""
	}
	if l.isHeader {
		return cyanStyle.Bold(true).Render(truncate(l.title, helpKeyWidth+helpDescWidth))
	}
	// Pad the plain key text to width *before* styling it, not after —
	// padRight measures len(), which counts ANSI escape bytes once a style
	// is applied. Styling first made any key of ~8+ visible chars (e.g.
	// "Ctrl+R") already exceed helpKeyWidth in raw byte length, so padRight
	// added zero padding and the description ran straight into the key
	// with no gap at all. Found while visually verifying this cheatsheet
	// through the pty harness — the same class of styling-vs-layout-math
	// bug as this session's other fixes, just manifesting as misalignment
	// instead of overflow.
	return yellowStyle.Render(padRight(truncate(l.keys, helpKeyWidth), helpKeyWidth)) +
		dimStyle.Render(truncate(l.desc, helpDescWidth))
}

// View matches HelpPopup.tsx: a double-bordered cyan box replacing the
// two-panel body (Header/StatusBar stay visible around it), two scrollable
// columns of flattened sections.
func (h helpPopupState) View(height, width int) string {
	viewHeight := max(height-1, 1) // title row
	maxScroll := helpMaxScroll(width, viewHeight)
	scroll := min(h.Scroll, maxScroll)

	leftLines, rightLines := helpColumns(width)
	leftSlice := sliceHelpLines(leftLines, scroll, viewHeight)
	rightSlice := sliceHelpLines(rightLines, scroll, viewHeight)

	var leftCol, rightCol []string
	for _, l := range leftSlice {
		leftCol = append(leftCol, renderHelpLine(l))
	}
	for _, l := range rightSlice {
		rightCol = append(rightCol, renderHelpLine(l))
	}

	colWidth := helpKeyWidth + helpDescWidth
	body := strings.Join(leftCol, "\n")
	if rightLines != nil {
		body = lipgloss.JoinHorizontal(lipgloss.Top,
			lipgloss.NewStyle().Width(colWidth).Render(body),
			strings.Repeat(" ", helpColGap),
			lipgloss.NewStyle().Width(colWidth).Render(strings.Join(rightCol, "\n")),
		)
	}

	titleRight := "?/Esc: close"
	if maxScroll > 0 {
		titleRight = "j/k: scroll  g/G: top/bottom  " + titleRight
	}
	titleGap := max(width-4-lipgloss.Width("KEYBOARD SHORTCUTS")-lipgloss.Width(titleRight), 1)
	title := boldStyle.Render("KEYBOARD SHORTCUTS") + strings.Repeat(" ", titleGap) + dimStyle.Render(titleRight)

	content := title + "\n" + body

	return lipgloss.NewStyle().
		Width(width-2).
		Height(height).
		Padding(0, 1).
		BorderStyle(lipgloss.DoubleBorder()).
		BorderForeground(activeBorderColor).
		Render(content)
}

func sliceHelpLines(lines []helpLine, start, count int) []helpLine {
	end := min(start+count, len(lines))
	if start >= end {
		return nil
	}
	return lines[start:end]
}
