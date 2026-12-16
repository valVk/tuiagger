package tui

import (
	bkey "github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
)

// Keys while typing. The shell-style defaults of bubbles (Ctrl+a, Ctrl+e,
// Alt+b and so on) are left out: they are not what the same keys do in the
// rest of the app.
var (
	keyLeft       = bkey.NewBinding(bkey.WithKeys("left"))
	keyRight      = bkey.NewBinding(bkey.WithKeys("right"))
	keyWordLeft   = bkey.NewBinding(bkey.WithKeys("ctrl+left", "alt+left"))
	keyWordRight  = bkey.NewBinding(bkey.WithKeys("ctrl+right", "alt+right"))
	keyHome       = bkey.NewBinding(bkey.WithKeys("home"))
	keyEnd        = bkey.NewBinding(bkey.WithKeys("end"))
	keyBackspace  = bkey.NewBinding(bkey.WithKeys("backspace"))
	keyDelete     = bkey.NewBinding(bkey.WithKeys("delete"))
	keyDeleteWord = bkey.NewBinding(bkey.WithKeys("ctrl+w", "alt+backspace"))
	keyDeleteLine = bkey.NewBinding(bkey.WithKeys("ctrl+u"))
	keyPaste      = bkey.NewBinding(bkey.WithKeys("ctrl+v"))
)

func newTextInput() textinput.Model {
	input := textinput.New()
	input.KeyMap = textinput.KeyMap{
		CharacterForward: keyRight, CharacterBackward: keyLeft,
		WordForward: keyWordRight, WordBackward: keyWordLeft,
		LineStart: keyHome, LineEnd: keyEnd,
		DeleteCharacterBackward: keyBackspace, DeleteCharacterForward: keyDelete,
		DeleteWordBackward: keyDeleteWord, DeleteBeforeCursor: keyDeleteLine,
		Paste: keyPaste,
	}
	return input
}

func bodyKeyMap() textarea.KeyMap {
	return textarea.KeyMap{
		CharacterForward: keyRight, CharacterBackward: keyLeft,
		WordForward: keyWordRight, WordBackward: keyWordLeft,
		LineNext: bkey.NewBinding(bkey.WithKeys("down")), LinePrevious: bkey.NewBinding(bkey.WithKeys("up")),
		LineStart: keyHome, LineEnd: keyEnd,
		InputBegin: bkey.NewBinding(bkey.WithKeys("ctrl+home")), InputEnd: bkey.NewBinding(bkey.WithKeys("ctrl+end")),
		DeleteCharacterBackward: keyBackspace, DeleteCharacterForward: keyDelete,
		DeleteWordBackward: keyDeleteWord, DeleteBeforeCursor: keyDeleteLine,
		InsertNewline: bkey.NewBinding(bkey.WithKeys("enter")),
		Paste:         keyPaste,
	}
}

// startInsert puts value into a field to edit it. As in vim, the key "i"
// starts at its beginning and any other at its end.
func startInsert(input textinput.Model, value, key string) textinput.Model {
	input.SetValue(value)
	if key == "i" {
		input.CursorStart()
	} else {
		input.CursorEnd()
	}
	input.Focus()
	return input
}
