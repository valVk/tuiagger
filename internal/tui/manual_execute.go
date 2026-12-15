package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

// manualExecute runs the in-progress manual draft, matching App.tsx's
// handleManualExecuteFromState.
func (m Model) manualExecute() (Model, tea.Cmd) {
	name := ""
	if m.Manual.EditingRequest != nil {
		name = m.Manual.EditingRequest.Name
	}
	return m.start(manualOwner, runner.FromSaved(name, m.Manual.request(), m.Spec.Spec, m.SelectedServer, nil), nil)
}

// savedRequestExecute runs a persisted saved request directly from
// browse mode, matching App.tsx's executeCurrentEndpoint's savedRequest
// branch (browse-mode 'e' quick-execute).
func (m Model) savedRequestExecute(sr *storage.SavedRequest) (Model, tea.Cmd) {
	return m.start(savedItemID(sr), runner.FromSaved(sr.Name, sr.ManualRequestState, m.Spec.Spec, m.SelectedServer, nil), nil)
}
