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
	if m.Info.Servers.Editing || m.Info.Servers.Deleting != nil {
		return m.handleServersKey(msg)
	}
	if m.Info.Auth.Editing {
		var cmd tea.Cmd
		m.Info.Auth, cmd = m.Info.Auth.UpdateEdit(msg, m.Store)
		return m, cmd
	}
	if m.Info.Auth.Clearing != "" {
		m.Info.Auth = m.Info.Auth.UpdateClearKey(msg.String(), m.Store)
		return m, nil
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

	if m.Info.Environments.Deleting != "" || m.Info.Environments.DeletingVar != "" {
		m.Info.Environments = m.Info.Environments.UpdateDeleteKey(msg.String(), m.Store)
		return m, nil
	}

	if m.Info.Settings.Editing {
		return m.handleSettingsKey(msg)
	}

	key := msg.String()
	inEnvEdit := m.Info.Section == infoEnvironments && m.Info.Environments.SubView == envViewEdit
	// Esc leaves an environment's variables first.
	if key == "," {
		m.ShowInfo = false
		return m, nil
	}
	if key == "esc" && !inEnvEdit {
		m.ShowInfo = false
		return m, nil
	}
	switch key {
	case "tab":
		m = m.jumpInfoSection(1)
		return m, nil
	case "shift+tab":
		m = m.jumpInfoSection(-1)
		return m, nil
	case "j", "down", "k", "up", "g", "G":
		if !inEnvEdit {
			return m.moveInInfo(key), nil
		}
	}

	switch m.Info.Section {
	case infoServers:
		return m.handleServersKey(msg)
	case infoAuth:
		if key == "t" {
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
	}
	return m, nil
}

// jumpInfoSection goes step sections further, around the ends.
func (m Model) jumpInfoSection(step int) Model {
	order := m.infoSections()
	i := max(slices.Index(order, m.Info.Section), 0)
	m.Info.Section = order[(i+step+len(order))%len(order)]
	m.Info.Environments.SubView = envViewList
	return m
}

// infoCursor is the selected row of a section and how many rows it has.
func (m *Model) infoCursor(s infoSection) (cursor *int, rows int) {
	switch s {
	case infoAuth:
		return &m.Info.Auth.Cursor, len(m.authRows())
	case infoEnvironments:
		return &m.Info.Environments.Cursor, len(m.Info.Environments.Envs.Environments)
	case infoSettings:
		return &m.Info.Settings.Cursor, len(settings)
	case infoProblems:
		return &m.Info.Problems.Scroll, len(m.specProblems())
	}
	return &m.Info.Servers.Cursor, len(m.serverRows())
}

// moveInInfo moves through the rows of all sections as one list, which ends
// at the first and the last row. A section without rows is one stop, as
// something can be added to it.
func (m Model) moveInInfo(key string) Model {
	order := m.infoSections()
	i := max(slices.Index(order, m.Info.Section), 0)
	first := func(i int) {
		m.Info.Section = order[i]
		cursor, _ := m.infoCursor(order[i])
		*cursor = 0
	}
	last := func(i int) {
		m.Info.Section = order[i]
		cursor, rows := m.infoCursor(order[i])
		*cursor = max(rows-1, 0)
	}
	cursor, rows := m.infoCursor(order[i])
	switch key {
	case "j", "down":
		if *cursor < rows-1 {
			*cursor++
		} else if i < len(order)-1 {
			first(i + 1)
		}
	case "k", "up":
		if *cursor > 0 {
			*cursor--
		} else if i > 0 {
			last(i - 1)
		}
	case "g":
		first(0)
	case "G":
		last(len(order) - 1)
	}
	m.Info.Servers.Status, m.Info.Environments.Status = "", ""
	return m
}

// infoSections lists the sections shown, from top to bottom.
func (m Model) infoSections() []infoSection {
	order := []infoSection{infoServers}
	if len(m.authRows()) > 0 {
		order = append(order, infoAuth)
	}
	order = append(order, infoEnvironments, infoSettings)
	if len(m.specProblems()) > 0 {
		order = append(order, infoProblems)
	}
	return order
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
		spec := groups[0].Spec.Spec
		info := spec.Info
		lines = append(lines, project+boldStyle.Render(info.Title)+dimStyle.Render("  v"+info.Version+"  OpenAPI "+spec.OpenAPI))
		lines = append(lines, renderSpecInfo(spec, inner)...)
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

	// Too tall for the terminal: scroll along with the selected row, leaving
	// more room below it, where forms open.
	if len(lines) > height {
		start := min(activeStart, len(lines)-height)
		for i := activeStart; i < len(lines); i++ {
			if strings.HasPrefix(ansi.Strip(lines[i]), "> ") {
				start = max(min(i-height/3, len(lines)-height), 0)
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
