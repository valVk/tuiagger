package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
)

var (
	activeBorderColor   = lipgloss.Color("6") // cyan
	inactiveBorderColor = lipgloss.Color("8") // gray
	dimStyle            = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	boldStyle           = lipgloss.NewStyle().Bold(true)
	cyanStyle           = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	yellowStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	greenBoldStyle      = lipgloss.NewStyle().Foreground(color2xx).Bold(true)
)

// hint is one "key:label" pair rendered with a cyan key and a dim label,
// matching StatusBar.tsx's ShortcutList (a flat dim string loses the
// key/label distinction that makes the hint scannable).
type hint struct{ key, label string }

func renderHints(hints []hint) string {
	parts := make([]string, len(hints))
	for i, h := range hints {
		parts[i] = cyanStyle.Render(h.key) + dimStyle.Render(":"+h.label)
	}
	return strings.Join(parts, dimStyle.Render("  "))
}

// button is one bracketed action hint, e.g. "[ Execute (e) ]", matching the
// TS RightPanel's inline "[ Try it out (t) ][ Execute (e) ]" banner.
type button struct {
	text  string
	style lipgloss.Style
}

func renderButtons(buttons []button) string {
	parts := make([]string, len(buttons))
	for i, b := range buttons {
		parts[i] = dimStyle.Render("[ ") + b.style.Render(b.text) + dimStyle.Render(" ]")
	}
	return strings.Join(parts, " ")
}

// panelBorderStyle matches every focusable Box in the TS app
// (LeftPanel/RightPanel/ManualRequestPanel): `borderStyle={isActive ? 'bold'
// : 'single'} borderColor={isActive ? 'cyan' : 'gray'}` — the active state
// changes the border's *weight* (thick line chars), not just its color.
func panelBorderStyle(active bool) (lipgloss.Border, lipgloss.Color) {
	if active {
		return lipgloss.ThickBorder(), activeBorderColor
	}
	return lipgloss.NormalBorder(), inactiveBorderColor
}

func (m Model) View() string {
	if m.Quitting {
		return ""
	}
	if m.Width == 0 {
		return "loading..."
	}

	// Matches App.tsx: loading/error replace the entire UI (no
	// Header/panels/StatusBar), not just the content area.
	if m.SpecLoading {
		return lipgloss.NewStyle().Padding(2, 2).Render(cyanStyle.Render("Loading OpenAPI specification..."))
	}
	if m.SpecError != "" {
		errStyle := lipgloss.NewStyle().Foreground(color5xx)
		return lipgloss.NewStyle().Padding(2, 2).Render(strings.Join([]string{
			errStyle.Bold(true).Render("Error loading OpenAPI specification"),
			errStyle.Render(m.SpecError),
			"",
			dimStyle.Render("Source: " + m.Source),
			dimStyle.Render("Press Ctrl+R to retry or q to quit"),
		}, "\n"))
	}

	// Header and footer are each full 3-row boxes (border top + content +
	// border bottom, matching Header.tsx/StatusBar.tsx's default 4-sided
	// Ink Box), plus the panel row's own top+bottom border — 3+3+2 = 8.
	contentHeight := max(m.Height-8, 10)
	rightWidth, _, _ := m.rightPanelLayout()
	leftWidth := m.leftPanelWidth()

	var body string
	switch {
	case m.ShowHelp:
		body = m.Help.View(contentHeight, m.Width)
	case m.ShowInfo:
		body = m.renderInfoPopup(contentHeight, m.Width)
	case m.ShowSchemas:
		body = m.Schemas.View(contentHeight, m.Width)
	case m.ShowHistory:
		body = m.History.View(contentHeight, m.Width)
	case m.Mode == ModeManual && m.Manual.AuthForm.Active:
		body = m.Manual.AuthForm.View(contentHeight, m.Width)
	case m.Mode == ModeManual && m.Manual.ShowSaveDialog:
		body = m.Manual.SaveDialog.View(contentHeight, m.Width)
	case m.CollectionAuth.Form.Active:
		body = m.CollectionAuth.Form.View(contentHeight, m.Width)
	case m.Mode == ModeCollectionPrompt:
		body = m.CollectionPrompt.View(contentHeight, m.Width)
	case m.Mode == ModeRenameTag:
		body = m.RenameTag.View(contentHeight, m.Width)
	default:
		left := m.renderLeftPanel(contentHeight, leftWidth)
		var right string
		if m.Mode == ModeManual {
			right = m.renderManualPanel(contentHeight, rightWidth)
		} else {
			right = m.renderRightPanel(contentHeight, rightWidth)
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	}

	return lipgloss.JoinVertical(lipgloss.Left, m.renderHeader(), body, m.renderStatusBar())
}

func (m Model) renderHeader() string {
	title := "tuiagger"
	version := ""
	// Of the spec that what is selected belongs to.
	if spec, _ := m.specOf(m.currentCollectionID()); spec != nil {
		title = spec.Spec.Info.Title
		version = spec.Spec.Info.Version
	}
	left := boldStyle.Render(title)
	if version != "" {
		left += dimStyle.Render(" v" + version)
	}
	if m.CollectionName != "" {
		left = yellowStyle.Render("["+m.CollectionName+"] ") + left
	}

	right := ""
	if m.Settings.InsecureTLS {
		right += lipgloss.NewStyle().Foreground(color5xx).Render("TLS not verified  ")
	}
	if m.Spec != nil {
		if n := len(m.specProblems()); n > 0 {
			right += yellowStyle.Render(fmt.Sprintf("spec problems: %d  ", n))
		}
	}
	if name := runner.ActiveEnvironment(m.Store).Name; name != "" {
		right += yellowStyle.Render("env: " + name + "  ")
	}
	// The server of what is selected: a collection has its own.
	id := m.currentCollectionID()
	if spec, owner := m.specOf(id); spec != nil && (len(spec.Spec.Servers) > 0 || owner != nil && owner.CustomServer != "") {
		right += dimStyle.Render("server: ") + cyanStyle.Render(m.baseURL(id))
	}

	// Header.tsx's Box has a default (4-sided) border, not just a bottom
	// rule — matches every other focusable/framed Box in the TS app.
	style := lipgloss.NewStyle().
		Width(m.Width-2).
		Padding(0, 1).
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(inactiveBorderColor)

	// One row only, like the status bar; the title gives way to the server.
	avail := max(m.Width-4, 1)
	left = ansi.Truncate(left, max(avail-lipgloss.Width(right)-1, min(avail, 20)), "..")
	gap := max(avail-lipgloss.Width(left)-lipgloss.Width(right), 1)
	return style.Render(ansi.Truncate(left+strings.Repeat(" ", gap)+right, avail, ".."))
}

func (m Model) renderStatusBar() string {
	staticHints := []hint{{"q", "quit"}, {"?", "help"}}

	// A curated subset of the keys of the focused panel; hints for single
	// rows and sections stand next to them instead.
	var dynamicHints []hint
	switch {
	case m.inInsertMode():
		staticHints = nil
		dynamicHints = []hint{{"Esc", "done"}}
	case m.Mode == ModeRenameTag || m.Mode == ModeCollectionPrompt || m.CollectionAuth.Form.Active:
		staticHints = nil
		dynamicHints = []hint{{"Enter", "save"}, {"Esc", "cancel"}}
	case m.ShowInfo || m.ShowSchemas || m.ShowHistory || m.ShowHelp:
		staticHints = staticHints[:1]
		dynamicHints = []hint{{"Esc", "close"}}
	case m.Mode == ModeManual:
		staticHints = staticHints[:1]
		dynamicHints = []hint{
			{"j/k", "navigate"}, {"i", "edit"}, {"e", "execute"}, {"s", "save"}, {"Esc", "cancel"},
			{"p", "path"}, {"m", "method"}, {"A", "auth"}, {"P", "paste curl"},
		}
	case m.Mode == ModeTryIt:
		staticHints = staticHints[:1]
		dynamicHints = []hint{
			{"j/k", "navigate"}, {"i", "edit"}, {"e", "execute"}, {"Esc", "back"},
			{"p", "path"}, {"m", "method"}, {"r", "reset"},
		}
	default:
		staticHints = append(staticHints, hint{",", "info"}, hint{"Ctrl+r", "reload"})
		dynamicHints = m.browseHints()
	}

	position := fmt.Sprintf("%d/%d", m.safeLeftIndex()+1, len(m.FlatList))

	// StatusBar.tsx's Box also has a default (4-sided) border, and always
	// appends a "{cols}x{rows}" size indicator after the position.
	style := lipgloss.NewStyle().
		Width(m.Width-2).
		Padding(0, 1).
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(inactiveBorderColor)

	if m.Viewer.Prompt != promptNone {
		return style.Render(ansi.Truncate(m.Viewer.promptView(max(m.Width-4, 1)), max(m.Width-4, 1), ""))
	}
	if m.DeleteConfirm != nil {
		return style.Render(yellowStyle.Render(ansi.Truncate(m.deleteQuestion(), max(m.Width-4, 4), "..")))
	}
	if m.Notice != "" {
		return style.Render(yellowStyle.Render(truncate(m.Notice, max(m.Width-4, 4))))
	}

	if m.Loading {
		return style.Render(cyanStyle.Render("Executing request...") + dimStyle.Render("  Esc: cancel"))
	}

	left := renderHints(staticHints)
	if m.inInsertMode() {
		left = greenBoldStyle.Render("-- INSERT --")
	}
	tail := dimStyle.Render(fmt.Sprintf("  %s  %dx%d", position, m.Width, m.Height))
	// Drop hints that don't fit: a wrapped status bar makes the whole view
	// one row too tall. '?' lists every key anyway.
	avail := m.Width - 4
	for len(dynamicHints) > 0 && lipgloss.Width(left+renderHints(dynamicHints)+tail) >= avail {
		dynamicHints = dynamicHints[:len(dynamicHints)-1]
	}
	right := renderHints(dynamicHints) + tail
	gap := max(avail-lipgloss.Width(left)-lipgloss.Width(right), 1)
	return style.Render(ansi.Truncate(left+strings.Repeat(" ", gap)+right, max(avail, 1), ""))
}

// browseHints lists the most useful keys of the focused panel for the
// selected row.
func (m Model) browseHints() []hint {
	item := m.selectedItem()
	if item == nil {
		return []hint{{"o", "new collection"}, {"I", "import"}, {"m", "new request"}}
	}
	var hints []hint
	switch item.Type {
	case ItemEndpoint:
		hints = []hint{{"t", "try it"}, {"e", "execute"}}
	case ItemSavedRequest:
		hints = []hint{{"e", "execute"}, {"i", "edit"}}
	case ItemCollection:
		hints = []hint{{"A", "auth"}, {"V", "variables"}}
	}
	if m.ActivePanel == PanelRight {
		hints = append([]hint{{"h", "list"}, {"j/k", "scroll"}}, hints...)
		if m.viewerShown() {
			hints = append(hints, hint{"/", "find"})
		}
		return append(hints, hint{"m", "new request"}, hint{"[", "wide"})
	}
	hints = append([]hint{{"l", "details"}, {"j/k", "navigate"}, {"/", "find"}}, hints...)
	if item.Type == ItemSavedRequest || m.canRename(*item) {
		hints = append(hints, hint{"x", "delete"})
	}
	if m.canRename(*item) {
		hints = append(hints, hint{"R", "rename"})
	}
	return append(hints, hint{"m", "new request"}, hint{"o", "new collection"}, hint{"I", "import"}, hint{"S", "schemas"}, hint{"H", "history"}, hint{"[", "wide"})
}

func (m Model) renderRightPanel(height, width int) string {
	active := m.ActivePanel == PanelRight
	borderStyle, borderColor := panelBorderStyle(active)

	// Available columns inside the box: width minus the border (1 each
	// side) minus Padding(0,1) (1 each side) — Width() below already
	// counts padding internally (lipgloss), so only the border needs
	// subtracting from the outer width passed in.
	inner := max(width-4, 1)

	var lines []string
	// cursorLine, when set (try-it-out only), drives an auto-scroll-into-
	// view instead of the manual m.RightScroll offset — see
	// renderTryItLines's doc comment for why.
	cursorLine := -1
	item := m.selectedItem()
	switch {
	case m.Loading:
		lines = []string{cyanStyle.Render("Executing request...") + dimStyle.Render("  Esc: cancel")}
	case item == nil:
		lines = []string{dimStyle.Render("Select an endpoint from the left panel (j/k to navigate)")}
	case item.Type == ItemTag:
		lines = m.renderTagLines(item.group(), inner)
	case item.Type == ItemEndpoint && m.Mode == ModeTryIt:
		lines, cursorLine = m.renderTryItLines(item.Endpoint, inner)
	case item.Type == ItemEndpoint:
		lines = m.renderEndpointLines(item.Endpoint, active, inner)
	case item.Type == ItemSavedRequest:
		lines = m.renderSavedRequestLines(item.SavedRequest, inner)
	case item.Type == ItemCollection:
		lines = m.renderCollectionLines(item.Collection, inner)
	}

	visibleHeight := max(height-2, 1)
	start := min(m.RightScroll, max(len(lines)-1, 0))
	switch {
	case cursorLine < 0 || m.FreeScroll:
		// no auto-follow target, e.g. browse mode — pure manual scroll.
	case m.Mode == ModeTryIt && m.TryIt.BodyFocused && !m.TryIt.EditingBody:
		// BODY focused but not yet being typed into: let 'j' (see
		// handleBodyFocusedKey) scroll freely past it instead of being
		// snapped back to pin its first line in view.
		start = scrollToShowBelow(cursorLine, start, visibleHeight, len(lines))
	default:
		start = scrollToShow(cursorLine, start, visibleHeight, len(lines))
	}
	end := min(start+visibleHeight, len(lines))
	visible := clipLines(lines[start:end], inner)
	for len(visible) < visibleHeight {
		visible = append(visible, "")
	}

	return lipgloss.NewStyle().
		Width(width-2).
		Height(height).
		Padding(0, 1).
		BorderStyle(borderStyle).
		BorderForeground(borderColor).
		Render(strings.Join(visible, "\n"))
}

const (
	paramCursorWidth = 3
	paramNameWidth   = 25
	paramValueWidth  = 25
	// 16 rather than TS's 12: TS stacks "in" above "type" on two lines so
	// a 12-wide box never runs out of room; this port combines them on one
	// line ("in:type") to avoid doubling every row's height (see
	// renderParamRow's doc comment), so the column needs enough width for
	// the longest realistic combination ("header:integer", 14 chars) plus
	// a visible gap before DESCRIPTION.
	paramTypeWidth = 16
)

// paramTableHeader matches ParametersSection.tsx's column header row (a
// blank cursor column, then NAME/VALUE/TYPE/DESCRIPTION).
func paramTableHeader() string {
	return strings.Repeat(" ", paramCursorWidth) +
		dimStyle.Bold(true).Render(padRight("NAME", paramNameWidth)+padRight("VALUE", paramValueWidth)+padRight("TYPE", paramTypeWidth)+"DESCRIPTION")
}

// paramRowState is everything renderParamRow needs to reproduce
// SpecParamRow.tsx's row exactly — selected/editing/disabled state plus the
// live edit widget's rendered view (textinput.View(), when editing a
// non-enum value).
type paramRowState struct {
	param       openapi.Parameter
	value       string
	selected    bool
	editing     bool
	disabled    bool
	editingView string
}

// renderParamRow renders one PARAMETERS row for both browse (read-only,
// selected/editing always false) and try-it-out (editable) modes — the two
// share this one row renderer rather than each maintaining their own copy.
// Matches SpecParamRow.tsx column-for-column, with one deliberate
// adaptation: TS stacks the parameter's "in" (query/path/header) above its
// type in a two-line-tall flexbox cell; here, where each row is one line in
// a flat, line-sliced buffer, they're combined as "in:type" on one line
// instead of doubling every row's height.
func renderParamRow(s paramRowState, width int) []string {
	p := s.param

	// Cursor cell is padRight'd to paramCursorWidth (3), matching
	// SpecParamRow.tsx's `<Box width={3}>{'> '|'* '|'  '}</Box>` — the
	// literal 2-char marker plus Ink's own auto-pad to the box width.
	cursor := strings.Repeat(" ", paramCursorWidth)
	switch {
	case s.selected:
		cursor = cyanStyle.Render(padRight("> ", paramCursorWidth))
	case p.Required:
		cursor = lipgloss.NewStyle().Foreground(color5xx).Render(padRight("* ", paramCursorWidth))
	}

	// Every cell below pads its PLAIN text to the column width first, then
	// styles the padded result — not the other way around. Styling first
	// and padding second (the original approach) measures the ANSI-escaped
	// string's byte length, which is always >= the target width, so
	// padRight's len(s)>=width early-return fires and adds no real padding
	// at all — the same class of bug fixed once already in help.go's
	// renderHelpLine ("measure before you style, not after").
	name := p.Name
	nameStyle := lipgloss.NewStyle()
	switch {
	case s.selected:
		nameStyle = cyanStyle
	case s.disabled:
		nameStyle = lipgloss.NewStyle().Foreground(inactiveBorderColor)
	}
	nameCell := nameStyle.Strikethrough(s.disabled).Render(padRight(truncateTS(name, paramNameWidth), paramNameWidth))

	enumOpts := enumValues(p)
	placeholder := paramPlaceholder(p)

	var valueCell string
	switch {
	case s.editing && !s.disabled && len(enumOpts) > 0:
		current := s.value
		if current == "" {
			current = enumOpts[0]
		}
		plain := "< " + current + " >"
		pad := strings.Repeat(" ", max(paramValueWidth-ansi.StringWidth(plain), 0))
		valueCell = dimStyle.Render("< ") + cyanStyle.Render(current) + dimStyle.Render(" >") + pad
	case s.editing && !s.disabled:
		valueCell = padRight(s.editingView, paramValueWidth)
	default:
		valueStyle := lipgloss.NewStyle().Foreground(color2xx) // green
		switch {
		case s.disabled:
			valueStyle = lipgloss.NewStyle().Foreground(inactiveBorderColor)
		case s.selected:
			valueStyle = cyanStyle
		}
		display := s.value
		if display == "" {
			display = placeholder
		}
		if display == "" {
			display = "-"
		}
		valueCell = valueStyle.Render(padRight(truncateTS(display, paramValueWidth), paramValueWidth))
	}

	typeStr := "string"
	if p.Schema != nil && len(p.Schema.Type) > 0 {
		typeStr = p.Schema.Type[0]
	}
	typeStyle := yellowStyle
	if s.disabled {
		typeStyle = lipgloss.NewStyle().Foreground(inactiveBorderColor)
	}
	inPrefix := p.In + ":"
	typePlain := padRight(truncateTS(inPrefix+typeStr, paramTypeWidth), paramTypeWidth)
	prefixLen := min(len(inPrefix), len(typePlain)) // ASCII only
	typeCell := dimStyle.Render(typePlain[:prefixLen]) + typeStyle.Render(typePlain[prefixLen:])

	descWidth := max(width-paramCursorWidth-paramNameWidth-paramValueWidth-paramTypeWidth, 4)
	desc := dimStyle.Render(truncate(p.Description, descWidth))

	lines := []string{cursor + nameCell + valueCell + typeCell + desc}

	if len(enumOpts) > 0 && !s.disabled {
		hint := lipgloss.NewStyle().Foreground(activeBorderColor).Faint(true).
			Render("Allowed: " + strings.Join(enumOpts, " | "))
		lines = append(lines, strings.Repeat(" ", paramCursorWidth+paramNameWidth)+hint)
	}

	return lines
}

// truncateTS matches SpecParamRow.tsx's local truncate: text shorter than
// maxLen-1 passes through untouched; otherwise it's cut to maxLen-2 chars
// plus a 3-dot ellipsis (TS parity — distinct from this file's other
// truncate, which uses a 2-dot ellipsis and a maxLen-0 threshold).
func truncateTS(text string, maxLen int) string {
	if ansi.StringWidth(text) <= maxLen-1 {
		return text
	}
	if maxLen <= 2 {
		return ansi.Truncate(text, max(maxLen, 0), "")
	}
	return ansi.Truncate(text, maxLen-2, "") + "..."
}

// paramPlaceholder is shown for a parameter without an entered value: the
// default that will be sent, or else an example marked as such.
func paramPlaceholder(p openapi.Parameter) string {
	if v := request.ValueText(p.DefaultValue()); v != "" {
		return v
	}
	if v := request.ValueText(p.ExampleValue()); v != "" {
		return "e.g. " + v
	}
	return ""
}

// renderResponseBlock delegates to responseViewer.render, matching
// ResponseViewer.tsx exactly (status/tab header, request/response tab
// content, curl). "active" mirrors TS's `isActive={isActive && !isTryItMode}`
// — the viewer's interactive hints (position indicator, tab-toggle hint,
// selection hint) only show in browse mode with the right panel focused.
func (m Model) renderResponseBlock(width int) []string {
	if !m.viewerShown() {
		return nil
	}
	// Matches the try-it-out response-viewer keys now being wired up in
	// tryit.go (see its doc comment): the interactive hints (position
	// indicator, v/y hint, \:toggle) show whenever those keys actually
	// work, not just in browse mode.
	active := m.Mode != ModeBrowse || m.ActivePanel == PanelRight
	return append([]string{""}, m.Viewer.View(active, width)...)
}

// renderResponseTabs matches ResponsesSection.tsx: "Responses" (not
// "RESPONSES" — TS itself is inconsistent about heading case across
// sections, replicated as-is), a "Tab:next" hint when active with more than
// one status code, and — matching the TS ternary exactly — only the
// *active* tab gets its status color; inactive tabs render in the default
// terminal foreground, not dimmed or status-colored.
func renderResponseTabs(op *openapi.Operation, activeTab int, active bool, accept string) []string {
	codes := make([]string, len(op.Responses))
	byCode := make(map[string]openapi.Response, len(op.Responses))
	for i, r := range op.Responses {
		codes[i] = r.Status
		byCode[r.Status] = r.Response
	}
	sort.Strings(codes)
	if len(codes) == 0 {
		return nil
	}
	safeTab := activeTab % len(codes)

	heading := boldStyle.Render("Responses")
	if active && len(codes) > 1 {
		heading += dimStyle.Render(" Tab:next")
	}

	var tabLine strings.Builder
	for i, code := range codes {
		style := lipgloss.NewStyle()
		if i == safeTab {
			if statusNum, ok := parseStatus(code); ok {
				style = style.Foreground(StatusColor(statusNum))
			}
			style = style.Reverse(true).Bold(true)
		}
		tabLine.WriteString(style.Render(" " + code + " "))
		tabLine.WriteString(" ")
	}

	resp := byCode[codes[safeTab]]
	desc := " " + dimStyle.Render(resp.Description)
	if len(resp.Content) > 0 {
		types := sortedContentTypes(resp.Content)
		for i, ct := range types {
			if len(types) > 1 && ct == accept {
				types[i] = cyanStyle.Render(ct)
			} else {
				types[i] = dimStyle.Render(ct)
			}
		}
		desc += dimStyle.Render(" (") + strings.Join(types, dimStyle.Render(", ")) + dimStyle.Render(")")
		if active && len(types) > 1 {
			desc += dimStyle.Render(" A:next")
		}
	}
	lines := []string{"", heading, tabLine.String(), desc}
	for _, h := range resp.Headers {
		line := " " + cyanStyle.Render(h.Name) + dimStyle.Render(" (header)")
		if h.Schema != nil {
			line += " " + colorizeSchemaLine(strings.Join(strings.Fields(openapi.FormatSchema(h.Schema, 0)), " "))
		}
		lines = append(lines, line+dimStyle.Render("  "+h.Description))
	}
	for _, l := range resp.Links {
		lines = append(lines, " "+dimStyle.Render("link "+l))
	}
	schema := resp.Content[accept].Schema
	if schema == nil {
		schema = firstSchema(resp.Content)
	}
	if schema != nil {
		for l := range strings.SplitSeq(openapi.FormatSchema(schema, 0), "\n") {
			lines = append(lines, " "+colorizeSchemaLine(l))
		}
	}
	return lines
}

func sortedParameters(params []openapi.Parameter) []openapi.Parameter {
	out := make([]openapi.Parameter, 0, len(params))
	for _, p := range params {
		if p.Required {
			out = append(out, p)
		}
	}
	for _, p := range params {
		if !p.Required {
			out = append(out, p)
		}
	}
	return out
}

// firstSchema is the schema of the preferred content type, see
// sortedContentTypes.
func firstSchema(content map[string]openapi.MediaType) *openapi.Schema {
	for _, ct := range sortedContentTypes(content) {
		if schema := content[ct].Schema; schema != nil {
			return schema
		}
	}
	return nil
}

func contentTypesOf(content map[string]openapi.MediaType) string {
	types := make([]string, 0, len(content))
	for k := range content {
		types = append(types, k)
	}
	sort.Strings(types)
	return strings.Join(types, ", ")
}

func parseStatus(code string) (int, bool) {
	n := 0
	for _, c := range code {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// scrollToShow returns the minimal-motion scroll offset that brings line
// into the visible window [start, start+visibleHeight) — matches
// usePanelNavigation/useRightPanelKeyboard's scrollToParamRow intent
// (keep the focused row on screen without needlessly re-centering it).
func scrollToShow(line, start, visibleHeight, total int) int {
	switch {
	case line < start:
		start = line
	case line >= start+visibleHeight:
		start = line - visibleHeight + 1
	}
	return min(max(start, 0), max(total-visibleHeight, 0))
}

// scrollToShowBelow is scrollToShow's one-directional sibling: it nudges
// start down to reveal line if line is currently below the viewport, but
// — unlike scrollToShow — never snaps start back up once line has
// scrolled above it. scrollToShow's bidirectional pin is right for a
// single row that moves (PARAMETERS navigation: always keep the active
// row in view, whichever way the cursor moves), but wrong for a
// stationary multi-line region like the BODY box: pinning its first line
// from above made it impossible to ever scroll past it — found via a user
// report ("could not scroll down in tryout mode if body is active").
func scrollToShowBelow(line, start, visibleHeight, total int) int {
	if line >= start+visibleHeight {
		start = line - visibleHeight + 1
	}
	return min(max(start, 0), max(total-visibleHeight, 0))
}

// The helpers below measure terminal cells, not bytes: names and
// descriptions may contain any script, and some callers pass styled text.

func padRight(s string, width int) string {
	return s + strings.Repeat(" ", max(width-ansi.StringWidth(s), 0))
}

func truncate(s string, width int) string {
	if width <= 0 {
		return s
	}
	if width <= 2 {
		return ansi.Truncate(s, width, "")
	}
	return ansi.Truncate(s, width, "..")
}

// clipLines cuts every line to the panel's width. A longer one would be
// wrapped by the terminal box and push the layout off by a row.
func clipLines(lines []string, width int) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Truncate(l, width, "")
	}
	return out
}
