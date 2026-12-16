package tui

import (
	"slices"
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
	{"EVERYWHERE", []helpEntry{
		{"j / k", "Move down / up"},
		{"g / G", "First / last, top / bottom"},
		{"i / a", "Edit, cursor at the start / end"},
		{"Esc", "Stop typing and keep the text, go back"},
		{"o", "Add an item to the list"},
		{"x", "Delete"},
		{"Space", "Enable / disable"},
		{"c", "Change the type"},
		{"/", "Find (then n / N)"},
		{"Tab", "Next section or field"},
		{"Enter", "Open, select, confirm"},
		{"e", "Execute"},
		{"q", "Quit"},
	}},
	{"BROWSING  (both panels)", []helpEntry{
		{"h / l", "Focus left / right panel (also ← / →)"},
		{",", "Info panel (servers, auth, environments)"},
		{"t", "Try out the endpoint"},
		{"e", "Execute, with saved parameters"},
		{"i / a", "Edit the saved request"},
		{"m", "New manual request"},
		{"P", "New request from a curl command"},
		{"I", "Add OpenAPI specs (paths or URLs)"},
		{"S", "Browse schemas"},
		{"H", "History of executed requests"},
		{"Ctrl+r", "Reload / update the spec"},
		{"Esc", "Cancel a running request"},
		{"[", "Toggle left panel width"},
		{"?", "Toggle this help"},
	}},
	{helpLeft, []helpEntry{
		{"Enter", "Expand / collapse"},
		{"- / +", "Collapse / expand all"},
		{"/", "Find endpoints (Enter: keep, Esc: clear)"},
		{"o", "New empty collection"},
		{"x", "Delete (asks first)"},
		{"R", "Rename"},
		{"A", "Collection: edit its auth"},
		{"V", "Collection: variables in $EDITOR"},
	}},
	{helpRight, []helpEntry{
		{"j / k", "Scroll"},
		{"Tab", "Next response status"},
		{"T", "Next Accept content type"},
		{"< / >", "Edit pre-request / post-response script"},
		{"A / V", "Collection: auth / variables"},
	}},
	{"RESPONSE  (right panel and forms)", []helpEntry{
		{"J / K", "Move down / up"},
		{"g / G", "Top / bottom"},
		{"v", "Select lines (then also j / k)"},
		{"y", "Copy the selection, or the whole body"},
		{"Y", "Copy the curl command"},
		{"$", "Curl for sh / PowerShell / cmd"},
		{"/", "Find text, or .path to filter JSON"},
		{"n / N", "Next / previous match"},
		{"=", "Store the value in a variable"},
		{"w", "Save the body to a file"},
		{"\\", "Switch between request and response"},
		{"Esc", "Stop selecting, then clear the filter"},
	}},
	{"TRY IT OUT / MANUAL REQUEST", []helpEntry{
		{"e", "Execute (then j / k: back to the form)"},
		{"p", "Edit the path"},
		{"m", "Next HTTP method"},
		{"s", "Save (manual request)"},
		{"A", "Auth (manual request)"},
		{"P", "Paste a curl command (manual request)"},
		{"r", "Reset (try it out, asks first)"},
		{"T", "Next Accept content type (try it out)"},
		{"< / >", "Edit pre-request / post-response script"},
		{"g", "Back to the top"},
		{"Esc", "Leave (an unsaved draft is lost)"},
	}},
	{"PARAMETERS / HEADERS", []helpEntry{
		{"i / a", "Edit (Tab: name / value)"},
		{"← / →", "Cycle enum values while editing"},
		{"o", "Add a row"},
		{"Space", "Enable / disable"},
		{"x", "Delete an added row"},
		{"c", "Parameter in query / path"},
	}},
	{"BODY", []helpEntry{
		{"i / a", "Edit"},
		{"E", "Edit in $EDITOR"},
		{"c", "Next content type"},
		{"n", "Next documented example"},
		{"@path", "Attach a file (multipart / binary)"},
		{"Esc", "Back to the parameters"},
	}},
	{"INFO PANEL  (,)", []helpEntry{
		{"j / k", "Move, also between the sections"},
		{"Tab", "Jump to the next section"},
		{"Enter", "Select a server, activate an environment"},
		{"i / a", "Edit a credential, variables, a setting"},
		{"t", "Get an OAuth token (Auth)"},
		{"o", "New server / environment / variable"},
		{"x", "Delete / clear (asks first)"},
		{", / Esc", "Close"},
	}},
	{"DIALOGS  (save, auth, token, names)", []helpEntry{
		{"Tab", "Next field (forms: Shift+Tab back)"},
		{"← / →", "Choose; after the last tag: a new one"},
		{"Ctrl+n", "Next OAuth flow"},
		{"Enter", "Next field, or save"},
		{"Esc", "Cancel"},
	}},
	{"HISTORY  (H)  /  SCHEMAS  (S)", []helpEntry{
		{"Enter", "History: open in the request builder"},
		{"x", "History: delete (asks first)"},
		{"J / K", "Schemas: scroll the definition"},
		{"/", "Schemas: filter by name"},
		{"H / S / Esc", "Close"},
	}},
}

// Sections the help opens at.
const (
	helpLeft  = "LEFT PANEL"
	helpRight = "RIGHT PANEL"
)

// helpStart is the scroll position that shows the focused panel's keys.
func (m Model) helpStart() int {
	title := helpLeft
	if m.ActivePanel == PanelRight {
		title = helpRight
	}
	isTitle := func(l helpLine) bool { return l.isHeader && l.title == title }
	left, right := helpColumns(m.Width)
	start := max(slices.IndexFunc(left, isTitle), slices.IndexFunc(right, isTitle), 0)
	return min(start, helpMaxScroll(m.Width, m.helpHeight()))
}

// helpHeight is how many lines the help shows, the way View computes it.
func (m Model) helpHeight() int { return max(max(m.Height-8, 10)-1, 1) }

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
	var closePopup bool
	m.Help, closePopup = m.Help.Update(key, helpMaxScroll(m.Width, m.helpHeight()))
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
