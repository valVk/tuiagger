package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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

func newInfoPopupState() infoPopupState {
	return infoPopupState{
		Section:      infoServers,
		Auth:         newAuthPanelState(),
		Environments: newEnvironmentsPanelState(),
	}
}

// enterInfo opens the info popup, matching App.tsx's 'i' handler.
func (m Model) enterInfo() Model {
	m.ShowInfo = true
	m.Info = newInfoPopupState()
	// Start at what is selected in the list.
	id := m.currentCollectionID()
	m.Info.Servers.Cursor = max(slices.IndexFunc(m.serverRows(), func(r serverRow) bool { return r.ID == id && r.Active }), 0)
	m.Info.Auth.Cursor = max(slices.IndexFunc(m.authRows(), func(r authRow) bool { return r.ID == id }), 0)
	m.Info.Environments = m.Info.Environments.reload(m.Store)
	return m
}

// enterMainAuth opens the info popup at the main spec's auth.
func (m Model) enterMainAuth() Model {
	if len(authSchemeNames(m.Spec)) == 0 {
		m.Notice = m.mainTitle() + " declares no auth schemes; a saved request can have its own auth"
		return m
	}
	m = m.enterInfo()
	m.Info.Section = infoAuth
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
		rows := m.serverRows()
		m.Info.Servers, selected, closePopup = m.Info.Servers.Update(key, rows)
		if selected >= 0 && selected < len(rows) {
			m = m.selectServer(rows[selected])
		}
		if closePopup {
			m.ShowInfo = false
		}
	case infoAuth:
		if key == "o" {
			return m.enterOAuthForm(), nil
		}
		var keys []string
		for _, row := range m.authRows() {
			keys = append(keys, row.key())
		}
		m.Info.Auth = m.Info.Auth.UpdateNav(key, keys, m.Store)
	case infoEnvironments:
		m.Info.Environments = m.Info.Environments.UpdateListKey(key, m.Store)
	case infoSettings:
		return m.handleSettingsKey(msg)
	case infoProblems:
		m.Info.Problems = m.Info.Problems.Update(key, len(m.specProblems()))
	}
	return m, nil
}

func (m Model) nextInfoSection() infoSection {
	order := []infoSection{infoServers}
	if len(m.authRows()) > 0 {
		order = append(order, infoAuth)
	}
	order = append(order, infoEnvironments, infoSettings)
	if len(m.specProblems()) > 0 {
		order = append(order, infoProblems)
	}
	for i, s := range order {
		if s == m.Info.Section {
			return order[(i+1)%len(order)]
		}
	}
	return infoServers
}

func (m Model) renderInfoPopup(height, width int) string {
	var lines []string

	inner := max(width-4, 1)
	project := ""
	if m.CollectionName != "" {
		project = yellowStyle.Bold(true).Render("[" + m.CollectionName + "]  ")
	}
	if groups := m.specGroups(); len(groups) > 1 {
		// Each spec is described on its own row of the left panel.
		var titles []string
		for _, g := range groups {
			titles = append(titles, g.Title)
		}
		lines = append(lines, project+boldStyle.Render(strings.Join(titles, ", ")))
	} else {
		info := m.Spec.Spec.Info
		lines = append(lines, project+boldStyle.Render(info.Title)+dimStyle.Render("  v"+info.Version+"  OpenAPI "+m.Spec.Spec.OpenAPI))
		lines = append(lines, renderSpecInfo(m.Spec.Spec, inner)...)
	}

	activeStart := 0
	section := func(id infoSection, content []string) {
		lines = append(lines, "")
		if m.Info.Section == id {
			activeStart = len(lines)
		}
		lines = append(lines, content...)
	}
	section(infoServers, m.Info.Servers.View(m.serverRows(), m.Info.Section == infoServers, inner))
	if rows := m.authRows(); len(rows) > 0 {
		section(infoAuth, m.Info.Auth.View(rows, m.Store, m.Info.Section == infoAuth, inner))
	}
	section(infoEnvironments, m.Info.Environments.View(m.Info.Section == infoEnvironments, inner))
	section(infoSettings, m.Info.Settings.View(m.Settings, m.Info.Section == infoSettings, inner))
	if problems := m.specProblems(); len(problems) > 0 {
		section(infoProblems, m.Info.Problems.View(problems, m.Info.Section == infoProblems, inner))
	}

	// Too tall for the terminal: start at the section being used, or further
	// down if its selected row would be out of sight.
	if len(lines) > height {
		start := min(activeStart, len(lines)-height)
		for i := activeStart; i < len(lines); i++ {
			if strings.HasPrefix(ansi.Strip(lines[i]), "> ") {
				start = max(start, min(i-height/2, len(lines)-height))
				break
			}
		}
		lines = lines[start:]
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

// renderSpecInfo shows what a spec says about itself.
func renderSpecInfo(spec *openapi.Spec, width int) []string {
	var lines []string
	info := spec.Info
	if info.Description != "" {
		lines = append(lines, renderMarkdown(info.Description, width)...)
	}
	for _, fact := range [][]string{
		{"contact", info.ContactName, info.ContactEmail, info.ContactURL},
		{"license", info.LicenseName, info.LicenseURL},
		{"terms", info.TermsOfService},
	} {
		if value := strings.Join(strings.Fields(strings.Join(fact[1:], " ")), " "); value != "" {
			lines = append(lines, dimStyle.Render(fact[0]+": "+value))
		}
	}
	if docs := spec.ExternalDocs; docs != nil {
		lines = append(lines, dimStyle.Render("docs: "+docs.URL))
	}
	return lines
}
