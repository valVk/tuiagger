package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/openapi"
)

type infoSection int

const (
	infoServers infoSection = iota
	infoAuth
	infoEnvironments
	infoSettings
	infoProblems
)

// infoPopupState composes the info popup's independent sections —
// SERVERS, AUTH, ENVIRONMENTS, SETTINGS, PROBLEMS — each its own nested component (own state,
// own Update, own View: serversPanelState/authPanelState/
// environmentsPanelState in infopopup_servers.go/infopopup_auth.go/
// infopopup_env.go/infopopup_settings.go). This parent owns only which section is active and
// dispatches to whichever one — replaces what was one 656-line file
// tangling all three concerns behind flat Model fields.
type infoPopupState struct {
	Section      infoSection
	Servers      serversPanelState
	Auth         authPanelState
	Environments environmentsPanelState
	Settings     settingsPanelState
	Problems     problemsPanelState
}

func newInfoPopupState(selectedServer int) infoPopupState {
	return infoPopupState{
		Section:      infoServers,
		Servers:      serversPanelState{Cursor: selectedServer},
		Auth:         newAuthPanelState(),
		Environments: newEnvironmentsPanelState(),
	}
}

// enterInfo opens the info popup, matching App.tsx's 'i' handler.
func (m Model) enterInfo() Model {
	m.ShowInfo = true
	m.Info = newInfoPopupState(m.SelectedServer)
	m.Info.Environments = m.Info.Environments.reload(m.Store)
	return m
}

// handleInfoKey is InfoPopup's own Update — the actual Mode-routed
// component entry point; Servers/Auth/Environments underneath are nested
// widgets with their own richer per-section signatures (see
// serversPanelState's doc comment for why).
func (m Model) handleInfoKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Any in-progress text edit gets first refusal at every keystroke —
	// matches useAuthKeyboard.ts/useEnvironmentsKeyboard.ts, whose own
	// `if (editingX) { ...; return; }` guards run before InfoPopup.tsx's
	// Tab/Esc section-switching ever sees the keystroke, so a value like
	// "internal" doesn't close the popup on its 'i', switch sections on its
	// (nonexistent) Tab, etc.
	if m.Info.Auth.Editing {
		var cmd tea.Cmd
		m.Info.Auth, cmd = m.Info.Auth.UpdateEdit(msg, m.Store)
		return m, cmd
	}
	if m.Info.Auth.Form.Active {
		return m.handleOAuthFormKey(msg)
	}
	if m.Info.Environments.InsertingVar {
		var cmd tea.Cmd
		m.Info.Environments, cmd = m.Info.Environments.UpdateVarEditKey(msg, m.Store)
		return m, cmd
	}
	if m.Info.Environments.AddingEnv {
		var cmd tea.Cmd
		m.Info.Environments, cmd = m.Info.Environments.UpdateNewNameKey(msg, m.Store)
		return m, cmd
	}

	if m.Info.Environments.Deleting != "" {
		m.Info.Environments = m.Info.Environments.UpdateDeleteKey(msg.String(), m.Store)
		return m, nil
	}

	if m.Info.Settings.Editing {
		return m.handleSettingsKey(msg)
	}

	key := msg.String()
	inEnvEdit := m.Info.Section == infoEnvironments && m.Info.Environments.SubView == envViewEdit
	// TS's InfoPopup.tsx closes on 'i' everywhere except inside the
	// environment variable table (`key.escape || (input === 'i' &&
	// !(section === 'environments' && envView === 'edit'))`) — but its Esc
	// always closes the *whole* popup, even from env edit view, because
	// useEnvironmentsKeyboard.ts has no escape case there at all. That
	// leaves no way back to the environment list short of closing and
	// reopening the popup. CLAUDE.md/HelpPopup.tsx both document "Esc: back
	// to list" as the intended shortcut, so — deliberately diverging from
	// the TS source here — Esc backs out of edit view first and only closes
	// the popup on a second press.
	if key == "i" && !inEnvEdit {
		m.ShowInfo = false
		return m, nil
	}
	if key == "esc" && !inEnvEdit {
		m.ShowInfo = false
		return m, nil
	}
	if key == "tab" {
		m.Info.Section = m.nextInfoSection()
		return m, nil
	}

	switch m.Info.Section {
	case infoServers:
		var selected int
		var closePopup bool
		m.Info.Servers, selected, closePopup = m.Info.Servers.Update(key, m.servers())
		if selected >= 0 {
			m.SelectedServer = selected
		}
		if closePopup {
			m.ShowInfo = false
		}
	case infoAuth:
		if key == "o" {
			return m.enterOAuthForm(), nil
		}
		m.Info.Auth = m.Info.Auth.UpdateNav(key, authSchemeNames(m.Spec), m.Store)
	case infoEnvironments:
		m.Info.Environments = m.Info.Environments.UpdateListKey(key, m.Store)
	case infoSettings:
		return m.handleSettingsKey(msg)
	case infoProblems:
		m.Info.Problems = m.Info.Problems.Update(key, len(m.Spec.Problems))
	}
	return m, nil
}

func (m Model) nextInfoSection() infoSection {
	order := []infoSection{infoServers}
	if m.Spec.Spec.Components != nil && len(m.Spec.Spec.Components.SecuritySchemes) > 0 {
		order = append(order, infoAuth)
	}
	order = append(order, infoEnvironments, infoSettings)
	if len(m.Spec.Problems) > 0 {
		order = append(order, infoProblems)
	}
	for i, s := range order {
		if s == m.Info.Section {
			return order[(i+1)%len(order)]
		}
	}
	return infoServers
}

func (m Model) servers() []openapi.Server {
	if len(m.Spec.Spec.Servers) == 0 {
		return []openapi.Server{{URL: "http://localhost", Description: "Default"}}
	}
	return m.Spec.Spec.Servers
}

func (m Model) renderInfoPopup(height, width int) string {
	var lines []string

	header := boldStyle.Render(m.Spec.Spec.Info.Title) + dimStyle.Render("  v"+m.Spec.Spec.Info.Version+"  OpenAPI "+m.Spec.Spec.OpenAPI)
	if m.CollectionName != "" {
		header = yellowStyle.Bold(true).Render("["+m.CollectionName+"]  ") + header
	}
	lines = append(lines, header)
	if m.Spec.Spec.Info.Description != "" {
		lines = append(lines, renderMarkdown(m.Spec.Spec.Info.Description, width-4)...)
	}

	inner := max(width-4, 1)

	info := m.Spec.Spec.Info
	for _, fact := range [][]string{
		{"contact", info.ContactName, info.ContactEmail, info.ContactURL},
		{"license", info.LicenseName, info.LicenseURL},
		{"terms", info.TermsOfService},
	} {
		if value := strings.Join(strings.Fields(strings.Join(fact[1:], " ")), " "); value != "" {
			lines = append(lines, dimStyle.Render(fact[0]+": "+value))
		}
	}
	if docs := m.Spec.Spec.ExternalDocs; docs != nil {
		lines = append(lines, dimStyle.Render("docs: "+docs.URL))
	}

	activeStart := 0
	section := func(id infoSection, content []string) {
		lines = append(lines, "")
		if m.Info.Section == id {
			activeStart = len(lines)
		}
		lines = append(lines, content...)
	}
	section(infoServers, m.Info.Servers.View(m.servers(), m.SelectedServer, m.Info.Section == infoServers, inner))
	if m.Spec.Spec.Components != nil && len(m.Spec.Spec.Components.SecuritySchemes) > 0 {
		section(infoAuth, m.Info.Auth.View(m.Spec, m.Store, m.Info.Section == infoAuth, inner))
	}
	section(infoEnvironments, m.Info.Environments.View(m.Info.Section == infoEnvironments, inner))
	section(infoSettings, m.Info.Settings.View(m.Settings, m.Info.Section == infoSettings, inner))
	if len(m.Spec.Problems) > 0 {
		section(infoProblems, m.Info.Problems.View(m.Spec.Problems, m.Info.Section == infoProblems, inner))
	}

	// Too tall for the terminal: start at the section being used.
	if len(lines) > height {
		lines = lines[min(activeStart, len(lines)-height):]
		lines = lines[:height]
	}

	return lipgloss.NewStyle().
		Width(width-2).
		Height(height).
		Padding(0, 1).
		BorderStyle(lipgloss.DoubleBorder()).
		BorderForeground(activeBorderColor).
		Render(strings.Join(clipLines(lines, inner), "\n"))
}
