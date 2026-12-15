package tui

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/bodyformat"
)

// bodyEditedMsg carries the text back from the external editor.
type bodyEditedMsg struct {
	text string
	err  error
}

func editBodyCmd(body, contentType string) tea.Cmd {
	ext := ".txt"
	switch {
	case bodyformat.IsJSON(contentType):
		ext = ".json"
	case bodyformat.IsXML(contentType):
		ext = ".xml"
	}
	return editTextCmd(body, "tuiagger-body-*"+ext, func(text string, err error) tea.Msg { return bodyEditedMsg{text: text, err: err} })
}

// editTextCmd opens text in $EDITOR (vi if unset), suspending the TUI until
// it exits. $EDITOR may include arguments, e.g. "code --wait".
func editTextCmd(text, filePattern string, done func(string, error) tea.Msg) tea.Cmd {
	fail := func(err error) tea.Cmd {
		return func() tea.Msg { return done("", err) }
	}
	f, err := os.CreateTemp("", filePattern) // created with mode 0600
	if err != nil {
		return fail(err)
	}
	path := f.Name()
	_, err = f.WriteString(text)
	if err = cmp.Or(err, f.Close()); err != nil {
		os.Remove(path)
		return fail(err)
	}

	args := strings.Fields(os.Getenv("EDITOR"))
	if len(args) == 0 {
		args = []string{"vi"}
	}
	return tea.ExecProcess(exec.Command(args[0], append(args[1:], path)...), func(err error) tea.Msg {
		defer os.Remove(path)
		if err != nil {
			return done("", fmt.Errorf("%s: %w", args[0], err))
		}
		edited, err := os.ReadFile(path)
		// Editors end files with a newline the text didn't have.
		return done(strings.TrimSuffix(string(edited), "\n"), err)
	})
}

func (m Model) applyEditedBody(msg bodyEditedMsg) Model {
	if msg.err != nil {
		m.Notice = "Editor failed: " + msg.err.Error()
		return m
	}
	switch m.Mode {
	case ModeTryIt:
		m.TryIt.Body = msg.text
	case ModeManual:
		m.Manual.Body = msg.text
	}
	return m
}
