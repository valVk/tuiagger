package tui

import (
	"strings"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/request"
)

// curlPastedMsg carries the clipboard's text.
type curlPastedMsg struct {
	text string
	err  error
}

// readClipboard is a variable so that tests don't touch the real clipboard.
var readClipboard = clipboard.ReadAll

func pasteCurlCmd() tea.Msg {
	text, err := readClipboard()
	return curlPastedMsg{text: text, err: err}
}

// applyPastedCurl replaces the manual draft with the curl command from the
// clipboard.
func (m Model) applyPastedCurl(msg curlPastedMsg) Model {
	if m.Mode != ModeManual {
		return m
	}
	if msg.err != nil {
		m.Notice = "Could not read the clipboard: " + msg.err.Error()
		return m
	}
	req, err := request.ParseCurl(msg.text)
	if err != nil {
		m.Notice = "Clipboard: " + err.Error()
		return m
	}
	// Relative to the selected server, the request follows later changes of
	// server and environment, and gets the spec's credentials.
	base := strings.TrimRight(m.baseURL(m.Manual.CollectionID), "/")
	if rest, ok := strings.CutPrefix(req.Path, base); ok && strings.Contains(base, "://") && (rest == "" || rest[0] == '/') {
		req.Path = "/" + strings.TrimPrefix(rest, "/")
	}
	req.Extras, req.CollectionID = m.Manual.Extras, m.Manual.CollectionID
	m.Manual = m.Manual.withRequest(req)
	m.Manual.ParamCursor = 0
	m.Notice = "Imported " + req.Method + " " + req.Path
	return m
}
