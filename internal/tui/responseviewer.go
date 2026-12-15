package tui

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
)

// responseViewport matches ResponseViewer.tsx's RESPONSE_VIEWPORT: a fixed
// 15-line window that auto-scrolls to keep the cursor visible, independent
// of the outer panel's own scroll (distinct J/K vs j/k keys, so both
// coexist without a focus-mode flag).
const responseViewport = 15

type respTab int

const (
	tabResponseBody respTab = iota
	tabRequestBody
)

// responseViewer is the visual-select-and-yank response body viewer: a
// request/response tab toggle, its own scroll-follow viewport, and a
// transient yank message.
// Curl is rendered as its own separate section below the body (see render)
// — not part of Lines/Cursor/the visual-selection scroll, since it's a
// fixed, always-fully-shown block, not something to navigate line by line.
type responseViewer struct {
	Lines      []string
	Cursor     int
	Selecting  bool
	SelStart   int
	Offset     int
	Tab        respTab
	Yanked     bool
	YankedCurl bool // distinct from Yanked so the "[...]" feedback names what was actually copied

	// Response/Curl are the component's own copy of the last executed
	// request's result — owned here (not passed in on every render call by
	// the root Model) so View only needs layout context (active/width), the
	// same shape as any other top-level component's View.
	Response *request.Response
	Curl     string
	// Owner is the list item the response belongs to, see viewerOwner.
	Owner string
	// Result holds test results and script output, if there are any.
	Result runner.Result
	// Shell is what the curl command is written for; it outlives responses.
	Shell request.Shell

	// Query highlights matching lines; Filter replaces Lines by the JSON
	// value at that path.
	Query  string
	Filter string

	Prompt      promptKind
	Input       textinput.Model
	CapturePath string
}

func newResponseViewer(body string) responseViewer {
	return responseViewer{Lines: strings.Split(body, "\n")}
}

// Update is responseViewer's component entry point — the root Model
// forwards responseMsg (a completed execute), yankExpiredMsg (its own
// yank-indicator timer), and tea.KeyMsg (already gated to only the keys
// the viewer owns — see handleKey's doc comment for why the gating/j-k
// remap stays a root routing decision rather than moving in here) into
// this. tea.KeyMsg handling is delegated to the lower-level, directly
// tested handleKey rather than duplicated.
func (v responseViewer) Update(msg tea.Msg) (responseViewer, tea.Cmd) {
	switch msg := msg.(type) {
	case responseMsg:
		if msg.response == nil {
			return v, nil
		}
		nv := newResponseViewer(msg.response.Body)
		nv.Response = msg.response
		nv.Curl = msg.curl
		nv.Owner = msg.owner
		nv.Shell = v.Shell
		if msg.result != nil {
			nv.Result = *msg.result
		}
		return nv, nil
	case yankExpiredMsg:
		if msg.curl {
			v.YankedCurl = false
		} else {
			v.Yanked = false
		}
		return v, nil
	case tea.KeyMsg:
		return v.handleKey(msg.String())
	}
	return v, nil
}

// View renders the viewer against its own Response/Curl — width/active are
// layout context supplied by whichever panel is embedding it (try-it-out,
// browse, or the manual builder), not state the viewer owns itself.
func (v responseViewer) View(active bool, width int) []string {
	return v.render(v.Response, v.curl(), active, width)
}

// yankExpiredMsg clears the transient "[yanked]"/"[curl yanked]" indicator,
// matching TS's setTimeout(..., 1500). Like the TS version, a second yank of
// the *same kind* within the window doesn't reset the timer — the first
// timer to fire always clears it, even if a newer yank message should still
// be showing. Curl (a Go-only addition) is deliberately kept a fully
// separate indicator/timer from the response-body yank rather than sharing
// one flag, since yanking the curl command has nothing to do with whatever
// visual selection or body content is currently showing.
type yankExpiredMsg struct{ curl bool }

func clearYankAfter() tea.Cmd {
	return tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return yankExpiredMsg{} })
}

func clearCurlYankAfter() tea.Cmd {
	return tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return yankExpiredMsg{curl: true} })
}

// handleKey processes '\' (tab toggle, always active) plus J/K/g/G/v/y/Esc
// (response-tab only — matches ResponseViewer.tsx's `if (responseTab !==
// 'response') return`, so navigating/yanking is a no-op while viewing the
// request tab).
func (v responseViewer) handleKey(keyStr string) (responseViewer, tea.Cmd) {
	if keyStr == `\` {
		if v.Tab == tabResponseBody {
			v.Tab = tabRequestBody
		} else {
			v.Tab = tabResponseBody
		}
		return v, nil
	}
	if v.Tab != tabResponseBody {
		return v, nil
	}

	switch keyStr {
	case "esc":
		v.Selecting = false
	case "v":
		if v.Selecting {
			v.Selecting = false
		} else {
			v.Selecting = true
			v.SelStart = v.Cursor
		}
	case "J", "down":
		v.moveCursor(v.Cursor + 1)
	case "K", "up":
		v.moveCursor(v.Cursor - 1)
	case "G":
		v.moveCursor(len(v.Lines) - 1)
	case "g":
		v.moveCursor(0)
	case "y":
		text := v.selectedText()
		v.Selecting = false
		v.Yanked = true
		return v, tea.Batch(yankCmd(text), clearYankAfter())
	}
	return v, nil
}

func (v *responseViewer) moveCursor(next int) {
	v.Cursor = max(0, min(next, len(v.Lines)-1))
	v.Offset = min(v.Offset, v.Cursor)
	if v.Cursor >= v.Offset+responseViewport {
		v.Offset = v.Cursor - responseViewport + 1
	}
}

func (v responseViewer) selectedText() string {
	if !v.Selecting {
		return strings.Join(v.Lines, "\n")
	}
	lo, hi := v.SelStart, v.Cursor
	if lo > hi {
		lo, hi = hi, lo
	}
	return strings.Join(v.Lines[lo:hi+1], "\n")
}

// yankCurl copies the generated curl command to the clipboard — a Go-only
// addition, not a TS port: ResponseViewer.tsx renders the curl command as
// plain read-only text with no way to copy it except manual terminal
// selection. Works regardless of which tab (request/response) is active or
// whether a visual selection is in progress, since the curl command
// represents the whole request, not the body being viewed.
func (v responseViewer) yankCurl(curl string) (responseViewer, tea.Cmd) {
	v.YankedCurl = true
	return v, tea.Batch(yankCmd(curl), clearCurlYankAfter())
}

func yankCmd(text string) tea.Cmd {
	return func() tea.Msg {
		_ = clipboard.WriteAll(text)
		return nil
	}
}

// curlHeadingLine matches the RESPONSE/REQUEST status line's own pattern —
// a bold section label plus a right-side hint that becomes "[curl yanked]"
// right after 'C' is pressed, same as the main status line's "[yanked]".
func curlHeadingLine(active, yankedCurl bool, shell request.Shell) string {
	left := boldStyle.Render("CURL")
	if shell != request.ShellPOSIX {
		left += dimStyle.Render(" for " + shell.String())
	}
	switch {
	case yankedCurl:
		left += lipgloss.NewStyle().Foreground(color2xx).Bold(true).Render("  [curl yanked]")
	case active:
		left += dimStyle.Render("  C: yank curl  $: shell")
	}
	return left
}

var (
	curlFlagRe    = regexp.MustCompile(`^(\s*)(curl|--?[A-Za-z][A-Za-z-]*)`)
	curlStringRe  = regexp.MustCompile(`'[^']*'|"[^"]*"`)
	curlFlagStyle = cyanStyle
	// yellowStyle reused for quoted strings — the app's existing ANSI-16
	// palette (see colors.go) doesn't have a dedicated "string" color, and
	// yellow renders close enough to the amber/orange typical editor
	// syntax themes use for strings.
	curlStringStyle = yellowStyle
)

// colorizeCurlLine gives the generated curl command basic syntax
// highlighting instead of rendering it all dim/gray: quoted string
// arguments (URLs, header values, JSON bodies) in one color, the leading
// "curl"/flag token (curl, -X, -H, -d, --data, ...) in another. A Go-only
// addition, not a TS port — TS renders curl as a single plain dim line.
func colorizeCurlLine(line string) string {
	var b strings.Builder
	last := 0
	for _, m := range curlStringRe.FindAllStringIndex(line, -1) {
		b.WriteString(colorizeCurlFlag(line[last:m[0]]))
		b.WriteString(curlStringStyle.Render(line[m[0]:m[1]]))
		last = m[1]
	}
	b.WriteString(colorizeCurlFlag(line[last:]))
	return b.String()
}

func colorizeCurlFlag(s string) string {
	loc := curlFlagRe.FindStringSubmatchIndex(s)
	if loc == nil {
		return s
	}
	return s[:loc[4]] + curlFlagStyle.Render(s[loc[4]:loc[5]]) + s[loc[5]:]
}

// statusColor matches ResponseViewer.tsx's own inline 3-way color — a
// distinct scale from colors.ts's 4-way getStatusColor used for the
// RESPONSES section's status tabs. TS applies this literally to whatever
// status is set, including 0 (network failure), which is < 300 and so
// renders green — an existing TS quirk, replicated here rather than fixed.
func responseStatusColor(status int) lipgloss.Color {
	switch {
	case status == 0: // never got a response
		return color5xx
	case status < 300:
		return color2xx
	case status < 400:
		return color4xx
	default:
		return color5xx
	}
}

// render matches ResponseViewer.tsx line-for-line: a status/tab header row,
// then either the REQUEST tab (method+url, headers, body) or the RESPONSE
// tab (headers, body with cursor/selection highlighting, contextual hint
// text, then a separate CURL section with its own heading/rule, syntax-
// colored). active gates the interactive hints (position indicator,
// tab-toggle hint, selection hint) exactly like the TS `isActive` prop.
func (v responseViewer) render(resp *request.Response, curl string, active bool, width int) []string {
	var lines []string

	tabLabel := "RESPONSE "
	if v.Tab == tabRequestBody {
		tabLabel = "REQUEST  "
	}
	statusText := boldStyle.Render(tabLabel) +
		lipgloss.NewStyle().Foreground(responseStatusColor(resp.Status)).Bold(true).Render(strconv.Itoa(resp.Status)+" "+resp.StatusText) +
		dimStyle.Render(" "+strconv.FormatInt(resp.TimeMs, 10)+"ms")
	if v.Yanked {
		statusText += lipgloss.NewStyle().Foreground(color2xx).Bold(true).Render("  [yanked]")
	}
	if v.YankedCurl {
		statusText += lipgloss.NewStyle().Foreground(color2xx).Bold(true).Render("  [curl yanked]")
	}

	if tests := v.Result.Tests; len(tests) > 0 {
		passed := 0
		for _, t := range tests {
			if t.Error == "" {
				passed++
			}
		}
		color := color2xx
		if passed < len(tests) {
			color = color5xx
		}
		statusText += lipgloss.NewStyle().Foreground(color).Render(fmt.Sprintf("  tests %d/%d", passed, len(tests)))
	}

	right := ""
	if v.Filter != "" {
		right += cyanStyle.Render(v.Filter + "  ")
	}
	matches := v.matches()
	if len(matches) > 0 {
		right += cyanStyle.Render(fmt.Sprintf("%q %d/%d  ", v.Query, slices.Index(matches, v.Cursor)+1, len(matches)))
	}
	if active && v.Tab == tabResponseBody {
		total := len(v.Lines)
		if total > responseViewport {
			right += dimStyle.Render("[" + strconv.Itoa(v.Cursor+1) + "/" + strconv.Itoa(total) + "]  ")
		}
	}
	requestTabStyle, responseTabStyle := dimStyle, dimStyle
	if v.Tab == tabRequestBody {
		requestTabStyle = cyanStyle
	} else {
		responseTabStyle = cyanStyle
	}
	right += requestTabStyle.Render("[ Request  ]") + responseTabStyle.Render("[ Response ]")
	if active {
		right += dimStyle.Render(` \:toggle`)
	}

	gap := max(width-lipgloss.Width(statusText)-lipgloss.Width(right), 1)
	lines = append(lines, statusText+strings.Repeat(" ", gap)+right)
	lines = append(lines, strings.Repeat("─", max(width, 0)))

	if resp.Error != "" {
		for l := range strings.SplitSeq(ansi.Wrap(resp.Error, max(width, 1), ""), "\n") {
			lines = append(lines, lipgloss.NewStyle().Foreground(color5xx).Render(l))
		}
	}

	if v.Tab == tabRequestBody {
		lines = append(lines, dimStyle.Bold(true).Render(resp.RequestMethod+" "+resp.RequestURL))
		for _, k := range sortedKeys(resp.RequestHeaders) {
			lines = append(lines, dimStyle.Render(k+": ")+resp.RequestHeaders[k])
		}
		if resp.RequestBody != "" {
			lines = append(lines, "", dimStyle.Bold(true).Render("BODY"))
			for l := range strings.SplitSeq(resp.RequestBody, "\n") {
				lines = append(lines, l)
			}
		}
		return lines
	}

	if len(resp.Headers) > 0 {
		for _, k := range sortedKeys(resp.Headers) {
			for value := range strings.SplitSeq(resp.Headers[k], "\n") {
				lines = append(lines, dimStyle.Render(k+": ")+value)
			}
		}
		lines = append(lines, strings.Repeat("─", max(width, 0)))
	}

	lo, hi := -1, -1
	if v.Selecting {
		lo, hi = v.SelStart, v.Cursor
		if lo > hi {
			lo, hi = hi, lo
		}
	}
	end := min(v.Offset+responseViewport, len(v.Lines))
	for i := v.Offset; i < end; i++ {
		text := v.Lines[i]
		if text == "" {
			text = " "
		}
		line := truncate(text, width)
		switch {
		case v.Selecting && i >= lo && i <= hi:
			line = lipgloss.NewStyle().Reverse(true).Render(line)
		case i == v.Cursor:
			line = cyanStyle.Render(line)
		case slices.Contains(matches, i):
			line = yellowStyle.Render(line)
		}
		lines = append(lines, line)
	}

	if active {
		switch {
		case v.Selecting:
			lines = append(lines, cyanStyle.Render("-- VISUAL --  y: yank selection  Esc: cancel"))
		default:
			// Always documents J/K/g/G here, not just when the body is
			// longer than one viewport — found via a user report that they
			// "lost" the J/K hint (it used to only show once content
			// overflowed, easy to miss that it's there at all otherwise).
			lines = append(lines, dimStyle.Render("J/K: move  g/G: ends  v: select  y: yank  w: save  F: find  =: to variable"))
		}
	}

	lines = append(lines, renderOutcome(v.Result, width)...)

	if curl != "" {
		lines = append(lines, "", curlHeadingLine(active, v.YankedCurl, v.Shell), strings.Repeat("─", max(width, 0)))
		for l := range strings.SplitSeq(curl, "\n") {
			lines = append(lines, colorizeCurlLine(truncate(l, width)))
		}
	}

	return lines
}

// renderOutcome lists test results and script output.
func renderOutcome(result runner.Result, width int) []string {
	var lines []string
	section := func(title string) {
		lines = append(lines, "", boldStyle.Render(title), strings.Repeat("─", max(width, 0)))
	}
	bad := lipgloss.NewStyle().Foreground(color5xx)
	if len(result.Tests) > 0 {
		section("TESTS")
		for _, t := range result.Tests {
			if t.Error == "" {
				lines = append(lines, lipgloss.NewStyle().Foreground(color2xx).Render("pass ")+t.Name)
			} else {
				lines = append(lines, bad.Render("fail ")+t.Name, bad.Render("     "+t.Error))
			}
		}
	}
	if len(result.Console) > 0 || result.ScriptError != "" {
		section("CONSOLE")
		lines = append(lines, result.Console...)
		if result.ScriptError != "" {
			lines = append(lines, bad.Render(result.ScriptError))
		}
	}
	return lines
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
