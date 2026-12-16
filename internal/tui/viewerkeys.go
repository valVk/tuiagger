package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/jsonpath"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

// promptKind is what the one-line prompt in the status bar asks for.
type promptKind int

const (
	promptNone promptKind = iota
	promptSearch
	promptCapture
)

// handleViewerKey handles the response viewer's keys, which are the same in
// browse, try-it-out and the manual builder. handled is false if the key
// means something to the panel around the viewer, too.
func (m Model) handleViewerKey(key string) (next Model, cmd tea.Cmd, handled bool) {
	if !m.viewerShown() {
		return m, nil, false
	}
	switch key {
	case "J", "K", "G", "v", "y", `\`:
		m.Viewer, cmd = m.Viewer.handleKey(key)
		return m, cmd, true
	case "w":
		return m, saveResponseCmd(m.Viewer.Response), true
	case "Y":
		// Independent of tab and selection: it stands for the whole request.
		if m.Viewer.curl() != "" {
			m.Viewer, cmd = m.Viewer.yankCurl(m.Viewer.curl())
			return m, cmd, true
		}
	case "$":
		m.Viewer.Shell = m.Viewer.Shell.Next()
		m.Notice = "curl for " + m.Viewer.Shell.String()
		return m, nil, true
	case "/":
		m.Viewer = m.Viewer.openPrompt(promptSearch, "find (.path filters JSON): ", "")
		return m, nil, true
	case "n", "N":
		if m.Viewer.Query != "" {
			m.Viewer = m.Viewer.nextMatch(key == "n")
			return m, nil, true
		}
	case "=":
		return m.openCapturePrompt(), nil, true
	case "j", "k":
		// While selecting, j/k extend the selection: otherwise the panel
		// would scroll out from under it, which looks like the selection
		// doesn't work.
		if m.Viewer.Selecting {
			m.Viewer, cmd = m.Viewer.handleKey(strings.ToUpper(key))
			return m, cmd, true
		}
	case "g":
		// Both the response and the panel jump to the top.
		m.Viewer, _ = m.Viewer.handleKey(key)
	case "esc":
		switch {
		case m.Viewer.Selecting:
			m.Viewer, _ = m.Viewer.handleKey(key)
			return m, nil, true
		case m.Viewer.Query != "" || m.Viewer.Filter != "":
			m.Viewer = m.Viewer.clearSearch()
			return m, nil, true
		}
	}
	return m, nil, false
}

func (m Model) openCapturePrompt() Model {
	path, err := m.Viewer.capturePath()
	if err != nil {
		m.Notice = err.Error()
		return m
	}
	name := ""
	for _, c := range m.extras().Captures {
		if c.Path == path {
			name = c.Variable
		}
	}
	m.Viewer.CapturePath = path
	m.Viewer = m.Viewer.openPrompt(promptCapture, "store "+path+" in variable: ", name)
	return m
}

func (m Model) handleViewerPromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	kind := m.Viewer.Prompt
	switch msg.String() {
	case "esc":
		m.Viewer.Prompt = promptNone
		return m, nil
	case "enter":
		value := strings.TrimSpace(m.Viewer.Input.Value())
		m.Viewer.Prompt = promptNone
		if kind == promptCapture {
			return m.setCapture(m.Viewer.CapturePath, value), nil
		}
		var err error
		if m.Viewer, err = m.Viewer.search(value); err != nil {
			m.Notice = err.Error()
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.Viewer.Input, cmd = m.Viewer.Input.Update(msg)
	return m, cmd
}

var variableNameRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*$`)

// setCapture stores the value at path in variable now and after every
// following run of this request. An empty name ends that.
func (m Model) setCapture(path, variable string) Model {
	if variable != "" && !variableNameRe.MatchString(variable) {
		m.Notice = "A variable name has letters, digits, _ and - only"
		return m
	}
	extras := m.extras()
	before := len(extras.Captures)
	extras.Captures = extras.WithCapture(path, variable)
	if m = m.withExtras(extras); m.Notice != "" {
		return m
	}
	if variable == "" {
		if len(extras.Captures) < before {
			m.Notice = path + " is no longer captured"
		}
		return m
	}
	value, err := runner.Extract(m.Viewer.Response, path)
	if err != nil {
		m.Notice = err.Error()
		return m
	}
	env, collectionID := runner.ActiveEnvironment(m.Store), m.currentCollectionID()
	if env.Name == "" && collectionID == "" && !m.grouped() {
		m.Notice = "Rule saved, but no environment is active to store " + variable + " in (press , and go down to ENVIRONMENTS)"
		return m
	}
	if err := runner.StoreVariables(m.Store, env.Name, collectionID, map[string]string{variable: value}, nil); err != nil {
		m.Notice = err.Error()
		return m
	}
	m.Notice = "{{" + variable + "}} is set now and after every run of this request"
	return m
}

// currentCollectionID is the collection of the request on screen, or "".
func (m Model) currentCollectionID() string {
	if m.Mode == ModeManual {
		return m.Manual.CollectionID
	}
	if item := m.selectedItem(); item != nil {
		return item.CollectionID
	}
	return ""
}

// extras is what is configured around the request on screen.
func (m Model) extras() storage.Extras {
	switch m.Mode {
	case ModeTryIt:
		return m.TryIt.Extras
	case ModeManual:
		return m.Manual.Extras
	}
	item := m.selectedItem()
	switch {
	case item == nil || m.Store == nil:
	case item.Type == ItemSavedRequest:
		return item.SavedRequest.Extras
	case item.Type == ItemEndpoint:
		if o := m.Store.GetEndpointOverride(string(item.Endpoint.Method), overridePath(item.Endpoint)); o != nil {
			return o.Extras
		}
	}
	return storage.Extras{}
}

func (m Model) withExtras(extras storage.Extras) Model {
	switch m.Mode {
	case ModeTryIt:
		m.TryIt.Extras = extras
		return m
	case ModeManual:
		m.Manual.Extras = extras
		return m
	}
	item := m.selectedItem()
	if item == nil || m.Store == nil {
		return m
	}
	var err error
	switch item.Type {
	case ItemSavedRequest:
		_, err = m.Store.UpdateSavedRequest(item.SavedRequest.ID, func(r *storage.SavedRequest) { r.Extras = extras })
		m = m.refreshSavedRequests()
	case ItemEndpoint:
		err = m.Store.UpdateEndpointOverride(string(item.Endpoint.Method), overridePath(item.Endpoint), func(o *storage.EndpointOverride) bool {
			o.Extras = extras
			return !isEmptyOverride(*o)
		})
	}
	return m.reportSave(err)
}

// scriptEditedMsg carries a script back from the external editor.
type scriptEditedMsg struct {
	post bool
	text string
	err  error
}

// editScriptCmd opens the pre-request (<) or post-response (>) script in
// $EDITOR.
func (m Model) editScriptCmd(key string) tea.Cmd {
	post := key == ">"
	source, name := m.extras().PreScript, "pre"
	if post {
		source, name = m.extras().PostScript, "post"
	}
	return editTextCmd(source, "tuiagger-"+name+"-script-*.js", func(text string, err error) tea.Msg {
		return scriptEditedMsg{post: post, text: strings.TrimSpace(text), err: err}
	})
}

func (m Model) applyEditedScript(msg scriptEditedMsg) Model {
	if msg.err != nil {
		m.Notice = "Editor failed: " + msg.err.Error()
		return m
	}
	extras := m.extras()
	m.Notice = "Pre-request script "
	if msg.post {
		extras.PostScript = msg.text
		m.Notice = "Post-response script "
	} else {
		extras.PreScript = msg.text
	}
	if msg.text == "" {
		m.Notice += "is empty"
	} else {
		m.Notice += "set"
	}
	return m.withExtras(extras) // replaces the notice if storing fails
}

// renderExtras summarizes scripts and captures, if there are any.
func renderExtras(e storage.Extras) []string {
	var lines []string
	var scripts []string
	if e.PreScript != "" {
		scripts = append(scripts, "pre-request (<)")
	}
	if e.PostScript != "" {
		scripts = append(scripts, "post-response (>)")
	}
	if len(scripts) > 0 {
		lines = append(lines, dimStyle.Render("scripts: ")+strings.Join(scripts, ", "))
	}
	for _, c := range e.Captures {
		lines = append(lines, dimStyle.Render("capture: ")+cyanStyle.Render("{{"+c.Variable+"}}")+dimStyle.Render(" from ")+c.Path)
	}
	return lines
}

// ---- Viewer state changes behind these keys.

func (v responseViewer) openPrompt(kind promptKind, label, value string) responseViewer {
	v.Prompt = kind
	v.Input = newTextInput()
	v.Input.Prompt = label
	v.Input.SetValue(value)
	v.Input.CursorEnd()
	v.Input.Focus()
	return v
}

func (v responseViewer) promptView(width int) string {
	hint := "  Enter: apply  Esc: cancel"
	return inputView(v.Input, max(width-len(hint), width/2)) + dimStyle.Render(hint)
}

// search jumps to the first line containing query, or shows only the JSON
// value at query if it is a path.
func (v responseViewer) search(query string) (responseViewer, error) {
	if strings.HasPrefix(query, ".") || strings.HasPrefix(query, "$") {
		return v.filter(query)
	}
	v.Tab = tabResponseBody
	v.Query = strings.ToLower(query)
	if v.Query == "" {
		return v.clearSearch(), nil
	}
	matches := v.matches()
	if len(matches) == 0 {
		v.Query = ""
		return v, fmt.Errorf("%q is not in the response", query)
	}
	for _, line := range matches {
		if line >= v.Cursor {
			v.moveCursor(line)
			return v, nil
		}
	}
	v.moveCursor(matches[0])
	return v, nil
}

func (v responseViewer) filter(path string) (responseViewer, error) {
	value, err := jsonpath.Get(v.Response.Raw, path)
	if err != nil {
		return v, err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, value, "", "  "); err != nil {
		return v, err
	}
	v = v.clearSearch()
	v.Filter = path
	v.Tab = tabResponseBody
	return v.showText(request.Printable(buf.String())), nil
}

func (v responseViewer) showText(text string) responseViewer {
	v.Lines = strings.Split(text, "\n")
	v.Cursor, v.Offset, v.Selecting = 0, 0, false
	return v
}

func (v responseViewer) clearSearch() responseViewer {
	v.Query = ""
	if v.Filter != "" {
		v.Filter = ""
		v = v.showText(v.Response.Body)
	}
	return v
}

// matches lists the lines containing Query.
func (v responseViewer) matches() []int {
	var out []int
	if v.Query == "" {
		return nil
	}
	for i, line := range v.Lines {
		if strings.Contains(strings.ToLower(line), v.Query) {
			out = append(out, i)
		}
	}
	return out
}

func (v responseViewer) nextMatch(forward bool) responseViewer {
	matches := v.matches()
	if len(matches) == 0 {
		return v
	}
	target := matches[0]
	if forward {
		for _, line := range matches {
			if line > v.Cursor {
				target = line
				break
			}
		}
	} else {
		target = matches[len(matches)-1]
		for _, line := range matches {
			if line < v.Cursor {
				target = line
			} else if line >= v.Cursor && target < v.Cursor {
				break
			}
		}
	}
	v.moveCursor(target)
	return v
}

// capturePath is the JSON path of the value under the cursor.
func (v responseViewer) capturePath() (string, error) {
	if strings.Contains(v.Filter, "*") || strings.Contains(v.Filter, "[]") {
		return "", fmt.Errorf("a value of a [*] filter can't be captured, filter by index instead")
	}
	path, ok := jsonpath.AtLine(v.Lines, v.Cursor)
	if !ok || !json.Valid(v.Response.Raw) {
		return "", fmt.Errorf("only values of a JSON response can be captured")
	}
	if v.Filter != "" {
		base := "$" + strings.TrimPrefix(strings.TrimSpace(v.Filter), "$")
		if base == "$." {
			base = "$"
		}
		path = base + strings.TrimPrefix(path, "$")
	}
	return path, nil
}

// curl is the command for the chosen shell.
func (v responseViewer) curl() string {
	if v.Response != nil && v.Response.CurlFor[v.Shell] != "" {
		return v.Response.CurlFor[v.Shell]
	}
	return v.Curl
}
