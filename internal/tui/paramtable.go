package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"
	"github.com/valVK/tuiagger/internal/storage"
)

// enterParamRowEdit populates the shared name/value widgets (see
// headertable.go — ParamField/NameInput/ValueInput are reused between the
// HEADERS table and PARAMETERS' custom/add-new row editing) for a custom
// or add-new PARAMETERS row edit. Caller sets its own
// ParamEditing/ParamAddNew flags, matching SpecParamRow.tsx/
// CustomParamRow.tsx/AddNewParamRow.tsx's edit-mode entry.
func (h headerTableState) enterParamRowEdit(name, value, key string) headerTableState {
	h.ParamField = "name"
	h.NameInput = startInsert(h.NameInput, name, key)
	h.ValueInput = startInsert(h.ValueInput, value, key)
	h.ValueInput.Blur()
	return h
}

// handleParamRowEditKey matches useParamNavigation.ts's insertMode branch
// for custom/add-new PARAMETERS rows: Tab toggles which field is focused,
// Enter commits (adding a new CustomParameter for the add-new row, or
// updating the existing one), and so does Esc, which also drops a new row
// without a name. Shared by
// try-it-out's handleCustomParamEditKey (non-spec-param branch) and the
// manual builder's handleManualParamEditKey — try-it-out's spec-param
// editing (enum cycling, disabled-row guard) has no manual-builder
// equivalent and stays in tryit.go.
//
// Returns the updated headerTableState, the updated custom-param slice
// (nil if unchanged — Esc/Tab/a keystroke that doesn't commit, or a
// rejected empty-name add-new), whether editing is now done (Esc, or a
// successful Enter commit — caller should clear its own ParamEditing
// flag and, for an add-new commit, move its cursor onto the new row),
// and any textinput cmd.
func (h headerTableState) handleParamRowEditKey(msg tea.KeyMsg, isAddNew bool, idx int, custom []storage.CustomParameter, newParamIn string) (headerTableState, []storage.CustomParameter, bool, tea.Cmd) {
	switch msg.String() {
	case "tab":
		if h.ParamField == "name" {
			h.ParamField = "value"
			h.NameInput.Blur()
			h.ValueInput.Focus()
		} else {
			h.ParamField = "name"
			h.ValueInput.Blur()
			h.NameInput.Focus()
		}
		return h, nil, false, nil
	case "enter", "esc":
		if isAddNew {
			name := strings.TrimSpace(h.NameInput.Value())
			if name == "" {
				return h, nil, msg.String() == "esc", nil
			}
			in := newParamIn
			if in == "" {
				in = "query"
			}
			updated := append(custom, storage.CustomParameter{
				ID: uuid.NewString(), Name: name, Value: h.ValueInput.Value(),
				In: in, Enabled: true,
			})
			return h, updated, true, nil
		}
		custom[idx].Name = h.NameInput.Value()
		custom[idx].Value = h.ValueInput.Value()
		return h, custom, true, nil
	}

	var cmd tea.Cmd
	if h.ParamField == "name" {
		h.NameInput, cmd = h.NameInput.Update(msg)
	} else {
		h.ValueInput, cmd = h.ValueInput.Update(msg)
	}
	return h, nil, false, cmd
}

// newCellInput is a text input inside a row. The row marks itself as
// selected, so the input's default "> " would be a second arrow.
func newCellInput() textinput.Model {
	input := newTextInput()
	input.Prompt = ""
	return input
}

// inputView renders a text input in at most width columns. A longer value
// scrolls to keep the cursor visible; an ellipsis marks each cut end.
// textinput's own Width is not used, as it would have to be updated with
// every change of the layout.
func inputView(input textinput.Model, width int) string {
	prompt := input.PromptStyle.Render(input.Prompt)
	width = max(width-ansi.StringWidth(prompt), 1)
	input.Prompt, input.Width = "", 0
	view := input.View()
	total := ansi.StringWidth(view)
	if total <= width {
		return prompt + view
	}
	cursor := ansi.StringWidth(string([]rune(input.Value())[:input.Position()]))
	left := max(min(cursor-width/2, total-width), 0)
	right := left + width
	if width < 5 {
		return prompt + ansi.Cut(view, left, right)
	}
	before, after := "", ""
	if left > 0 {
		before = dimStyle.Render("…")
		left++
	}
	if right < total {
		after = dimStyle.Render("…")
		right--
	}
	return prompt + before + ansi.Cut(view, left, right) + after
}
