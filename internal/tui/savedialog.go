package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/valVK/tuiagger/internal/storage"
)

// saveDialogState backs the 's' overlay in manual-request mode, matching
// ManualSaveDialog.tsx: a name field and a tag picker that cycles existing
// tags or drops into free-text entry for a brand-new one. If there are
// collections, one can be picked, and the tags are then its folders.
type saveDialogState struct {
	NameInput textinput.Model
	Targets   []saveTarget
	Target    int
	TagIndex  int

	NewTagMode  bool
	NewTagInput textinput.Model

	Focus string // "name" | "collection" | "tag" | "newTag"
}

// saveTarget is a collection with the tags to choose from.
type saveTarget struct {
	CollectionID string
	Name         string
	Tags         []string
}

// saveTargets lists where a request can be saved.
func (m Model) saveTargets() []saveTarget {
	var targets []saveTarget
	for _, c := range m.Collections {
		if c.ID == "" {
			tags := m.Folders[""]
			if !slices.Contains(tags, "default") {
				tags = append([]string{"default"}, tags...)
			}
			targets = append(targets, saveTarget{Name: c.Name, Tags: tags})
			continue
		}
		targets = append(targets, saveTarget{c.ID, c.Name, append([]string{""}, m.Folders[c.ID]...)})
	}
	if len(targets) == 0 {
		targets = []saveTarget{{Name: "(none)", Tags: []string{"default"}}}
	}
	return targets
}

func newSaveDialogState(targets []saveTarget, draft manualState) saveDialogState {
	target := max(slices.IndexFunc(targets, func(t saveTarget) bool { return t.CollectionID == draft.CollectionID }), 0)
	tags := targets[target].Tags
	name := newTextInput()
	name.Placeholder = "request name"
	name.Focus()
	tagIndex := 0
	if editing := draft.EditingRequest; editing != nil {
		name.SetValue(editing.Name)
		tagIndex = max(slices.Index(tags, editing.Tag), 0)
	} else if draft.CollectionID != "" {
		tagIndex = max(slices.Index(tags, draft.Folder), 0)
	}

	newTag := newTextInput()
	newTag.Placeholder = "new tag name"

	return saveDialogState{
		NameInput:   name,
		Targets:     targets,
		Target:      target,
		TagIndex:    tagIndex,
		NewTagInput: newTag,
		Focus:       "name",
	}
}

func (s saveDialogState) currentTag() string {
	if s.NewTagMode {
		return s.NewTagInput.Value()
	}
	if tags := s.target().Tags; s.TagIndex < len(tags) {
		return tags[s.TagIndex]
	}
	return ""
}

func (s saveDialogState) target() saveTarget { return s.Targets[s.Target] }

// complete reports whether the request can be saved like this. Only in a
// collection does it need no tag.
func (s saveDialogState) complete() bool {
	return strings.TrimSpace(s.NameInput.Value()) != "" &&
		(strings.TrimSpace(s.currentTag()) != "" || (s.target().CollectionID != "" && !s.NewTagMode))
}

// saveDialogResult signals what Update decided the parent should do —
// close on cancel, or persist+close on a successful save. Mirrors
// headerTableState's "report the change, let the parent apply it"
// convention (see headertable.go), since saving needs Manual-level
// (Model-owned: Store, exitManual) side effects this component can't
// perform itself.
type saveDialogResult int

const (
	saveDialogNone saveDialogResult = iota
	saveDialogCancelled
	saveDialogSaved
)

func (s saveDialogState) Update(msg tea.KeyMsg) (saveDialogState, saveDialogResult, tea.Cmd) {
	key := msg.String()

	if key == "esc" {
		if s.NewTagMode {
			s.NewTagMode = false
			s.NewTagInput.SetValue("")
			s.Focus = "tag"
			return s, saveDialogNone, nil
		}
		return s, saveDialogCancelled, nil
	}

	switch s.Focus {
	case "name":
		if key == "enter" || key == "tab" {
			s.Focus = "tag"
			if len(s.Targets) > 1 {
				s.Focus = "collection"
			}
			s.NameInput.Blur()
			return s, saveDialogNone, nil
		}
		var cmd tea.Cmd
		s.NameInput, cmd = s.NameInput.Update(msg)
		return s, saveDialogNone, cmd

	case "collection":
		step := map[string]int{"left": -1, "right": 1}[key]
		switch {
		case step != 0:
			s.Target = (s.Target + step + len(s.Targets)) % len(s.Targets)
			s.TagIndex = 0
		case key == "tab" || key == "enter":
			s.Focus = "tag"
		}
		return s, saveDialogNone, nil

	case "tag":
		switch key {
		case "left":
			if s.TagIndex > 0 {
				s.TagIndex--
			}
			return s, saveDialogNone, nil
		case "right":
			if s.TagIndex < len(s.target().Tags)-1 {
				s.TagIndex++
			} else {
				s.NewTagMode = true
				s.Focus = "newTag"
				s.NewTagInput.Focus()
			}
			return s, saveDialogNone, nil
		case "tab":
			s.Focus = "name"
			s.NameInput.Focus()
			return s, saveDialogNone, nil
		case "enter":
			if s.complete() {
				return s, saveDialogSaved, nil
			}
			return s, saveDialogNone, nil
		}
		return s, saveDialogNone, nil

	case "newTag":
		if key == "left" && s.NewTagInput.Value() == "" {
			s.NewTagMode = false
			s.Focus = "tag"
			return s, saveDialogNone, nil
		}
		if key == "enter" {
			if s.complete() {
				return s, saveDialogSaved, nil
			}
			return s, saveDialogNone, nil
		}
		var cmd tea.Cmd
		s.NewTagInput, cmd = s.NewTagInput.Update(msg)
		return s, saveDialogNone, cmd
	}

	return s, saveDialogNone, nil
}

func (m Model) handleSaveDialogKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var result saveDialogResult
	var cmd tea.Cmd
	m.Manual.SaveDialog, result, cmd = m.Manual.SaveDialog.Update(msg)
	switch result {
	case saveDialogCancelled:
		m.Manual.ShowSaveDialog = false
	case saveDialogSaved:
		name := strings.TrimSpace(m.Manual.SaveDialog.NameInput.Value())
		tag := strings.TrimSpace(m.Manual.SaveDialog.currentTag())
		return m.saveManualRequest(name, listGroup{m.Manual.SaveDialog.target().CollectionID, tag}), nil
	}
	return m, cmd
}

// saveManualRequest persists the in-progress manual draft, matching
// App.tsx's handleManualSaveFromDialog: creates the tag first if it's new,
// then adds or updates the SavedRequest, then returns to browse. If that
// fails, the dialog stays open so the draft isn't lost.
func (m Model) saveManualRequest(name string, group listGroup) Model {
	m.Manual.CollectionID = group.CollectionID
	manual, tag := m.Manual, group.Tag
	if m.Store == nil {
		return m.exitManual()
	}

	spec := m.Spec.Tags
	if group.CollectionID != "" {
		spec = append([]string{""}, m.Folders[group.CollectionID]...)
	}
	if tag != "default" && !slices.Contains(spec, tag) {
		if err := m.Store.AddCustomTag(storage.CustomTag{Name: tag, CollectionID: group.CollectionID}); err != nil {
			return m.reportSave(err)
		}
	}

	var updated *storage.SavedRequest
	var err error
	if manual.EditingRequest != nil {
		updated, err = m.Store.UpdateSavedRequest(manual.EditingRequest.ID, func(r *storage.SavedRequest) {
			r.ManualRequestState, r.Name, r.Tag = manual.request(), name, tag
		})
	}
	// Also when another tuiagger deleted the request being edited.
	if updated == nil && err == nil {
		_, err = m.Store.AddSavedRequest(storage.SavedRequest{ManualRequestState: manual.request(), Name: name, Tag: tag})
	}
	if err != nil {
		return m.reportSave(err)
	}

	return m.exitManual().refreshSavedRequests()
}

// View matches ManualSaveDialog.tsx: a centered double-bordered box with
// name field, tag picker, and hint line.
func (s saveDialogState) View(height, width int) string {
	nameLabel := "Name    "
	nameStyle := dimStyle
	if s.Focus == "name" {
		nameStyle = cyanStyle
	}
	nameLine := nameStyle.Render(nameLabel) + inputView(s.NameInput, 48)

	collectionLine := ""
	if len(s.Targets) > 1 {
		style := dimStyle
		if s.Focus == "collection" {
			style = cyanStyle
		}
		collectionLine = style.Render("In      ") + dimStyle.Render("← ") + ansi.Truncate(s.target().Name, 40, "..") + dimStyle.Render(" →") + "\n"
	}

	tagLabel := "Tag     "
	if s.target().CollectionID != "" {
		tagLabel = "Folder  "
	}
	tagStyle := dimStyle
	if s.Focus == "tag" || s.Focus == "newTag" {
		tagStyle = cyanStyle
	}
	var tagValue string
	if s.NewTagMode {
		tagValue = inputView(s.NewTagInput, 48)
	} else {
		current := s.currentTag()
		if current == "" {
			current = "(none)"
		}
		valStyle := lipgloss.NewStyle()
		if s.Focus == "tag" {
			valStyle = cyanStyle
		}
		tagValue = dimStyle.Render("← ") + valStyle.Render(current) + dimStyle.Render(" → new")
	}
	tagLine := tagStyle.Render(tagLabel) + tagValue

	content := lipgloss.JoinVertical(lipgloss.Left,
		lipgloss.NewStyle().Bold(true).Foreground(activeBorderColor).Width(56).Align(lipgloss.Center).Render("SAVE REQUEST"),
		"",
		nameLine,
		"",
		collectionLine+tagLine,
		"",
		dimStyle.Render("Tab: switch field  ←/→: choose  Enter: save  Esc: cancel"),
	)

	box := lipgloss.NewStyle().
		Border(lipgloss.DoubleBorder()).
		BorderForeground(activeBorderColor).
		Padding(1, 2).
		Width(60).
		Render(content)

	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
