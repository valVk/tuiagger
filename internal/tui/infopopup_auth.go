package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

// authPanelState backs the info popup's AUTH section — matches
// AuthSection.tsx/useAuthKeyboard.ts. Editing/Scheme/Input back
// editingScheme/editValue: Enter on a selected scheme starts editing its
// credential. A nested widget under infoPopupState, not a Mode-routed
// component itself — see serversPanelState's doc comment.
type authPanelState struct {
	Cursor  int
	Editing bool
	Scheme  string // authRow.key
	Input   textinput.Model

	// Form requests an OAuth token for the selected scheme; Status reports
	// how that went.
	Form   oauthFormState
	Status string
}

func newAuthPanelState() authPanelState {
	return authPanelState{Input: newCellInput()}
}

// UpdateNav handles row navigation and entering edit mode; UpdateEdit
// (below) takes over once Editing is true — mirrors the two-phase split
// every other custom-row editor in this package uses (see paramtable.go).
func (a authPanelState) UpdateNav(key string, names []string, store *storage.Store) authPanelState {
	switch key {
	case "j", "down":
		a.Cursor = min(a.Cursor+1, max(len(names)-1, 0))
	case "k", "up":
		a.Cursor = max(a.Cursor-1, 0)
	case "enter":
		if len(names) == 0 {
			return a
		}
		name := names[a.Cursor]
		value := ""
		if store != nil {
			value = store.LoadAuth().Credentials[name]
		}
		a.Editing = true
		a.Scheme = name
		a.Input.SetValue(value)
		a.Input.Focus()
	}
	return a
}

// UpdateEdit matches useAuthKeyboard.ts's editingScheme branch: Esc/Enter
// both commit and exit — there's no "cancel without saving", the TS
// source treats the two identically. If saving fails, only Esc exits.
func (a authPanelState) UpdateEdit(msg tea.KeyMsg, store *storage.Store) (authPanelState, tea.Cmd) {
	switch msg.String() {
	case "esc", "enter":
		a.Status = ""
		if store != nil {
			if err := store.SetCredential(a.Scheme, a.Input.Value()); err != nil {
				a.Status = err.Error()
			}
		}
		a.Editing = a.Status != "" && msg.String() == "enter"
		return a, nil
	}
	var cmd tea.Cmd
	a.Input, cmd = a.Input.Update(msg)
	return a, cmd
}

// authSchemeNames matches InfoPopup.tsx's
// `Object.entries(spec.components.securitySchemes)`, which iterates in the
// spec's original declaration order, not alphabetically.
func authSchemeNames(spec *openapi.ParsedSpec) []string {
	if spec.Spec.Components == nil {
		return nil
	}
	return spec.Spec.Components.SecuritySchemeOrder
}

func (a authPanelState) View(rows []authRow, store *storage.Store, active bool, width int) []string {
	title := boldStyle.Render("AUTH")
	if active {
		title = boldStyle.Foreground(activeBorderColor).Render("AUTH") + "  " +
			dimStyle.Render("Tab: switch  j/k: move  Enter: edit  Esc: close")
	}
	lines := []string{title, dimStyle.Render(strings.Repeat("─", width))}

	var creds map[string]string
	if store != nil {
		creds = store.LoadAuth().Credentials
	}
	for i, row := range rows {
		key, scheme := row.key(), row.Scheme
		if row.Heading != "" {
			lines = append(lines, yellowStyle.Render(row.Heading))
		}
		cursor := "  "
		style := lipgloss.NewStyle()
		if active && i == a.Cursor {
			cursor = cyanStyle.Render("> ")
			style = cyanStyle
		}
		label := authSchemeLabel(scheme)

		isEditing := active && a.Editing && a.Scheme == key
		var valueText string
		switch {
		case isEditing:
			valueText = a.Input.View()
		case creds[key] != "":
			display := creds[key]
			if len(display) > 20 {
				display = display[:20] + "…"
			}
			valueText = lipgloss.NewStyle().Foreground(color2xx).Render(display)
		default:
			valueText = dimStyle.Render(row.Note)
		}
		line := cursor + style.Bold(true).Render(row.Name) + dimStyle.Render("  "+label+"  ") + valueText
		if active && i == a.Cursor && !isEditing && !a.Form.Active && supportsTokenForm(scheme) {
			line += dimStyle.Render("  o: get token")
		}
		lines = append(lines, line)
		if active && a.Form.Active && a.Form.Scheme == key {
			lines = append(lines, a.Form.View()...)
		}
	}
	if a.Status != "" {
		lines = append(lines, yellowStyle.Render("  "+a.Status))
	}
	return lines
}

func authSchemeLabel(scheme openapi.SecurityScheme) string {
	switch scheme.Type {
	case "http":
		label := "http"
		if scheme.Scheme != "" {
			label = scheme.Scheme
			if scheme.BearerFormat != "" {
				label += " (" + scheme.BearerFormat + ")"
			}
			if strings.EqualFold(scheme.Scheme, "basic") {
				label += " (user:password)"
			}
		}
		return label
	case "apiKey":
		return "apiKey in " + scheme.In + " as " + scheme.Name
	default:
		return scheme.Type
	}
}

// enterOAuthForm opens the token form for the scheme under the cursor, if it
// has a flow that works from a terminal.
func (m Model) enterOAuthForm() Model {
	rows := m.authRows()
	if len(rows) == 0 {
		return m
	}
	row := rows[min(m.Info.Auth.Cursor, len(rows)-1)]
	if !supportsTokenForm(row.Scheme) {
		return m
	}
	var saved storage.OAuthClient
	if m.Store != nil {
		saved = m.Store.LoadAuth().OAuth[row.key()]
	}
	m.Info.Auth.Form = newOAuthForm(row.key(), row.Scheme, saved)
	m.Info.Auth.Status = ""
	return m
}

func (m Model) handleOAuthFormKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	form, result, cmd := m.Info.Auth.Form.Update(msg)
	m.Info.Auth.Form = form
	switch result {
	case oauthFormCancelled:
		m.Info.Auth.Form = oauthFormState{}
	case oauthFormSubmitted:
		var envVars map[string]string
		if m.Store != nil {
			if err := m.Store.SetOAuthClient(form.Scheme, form.client()); err != nil {
				m.Info.Auth.Status = err.Error()
				return m, nil
			}
			row, _ := m.authRow(form.Scheme)
			envVars = m.variables(row.ID)
		}
		m.Info.Auth.Form = oauthFormState{}
		if m.HTTPClient == nil {
			return m, nil
		}
		m.Info.Auth.Status = "Requesting token..."
		if form.flow().Type == openapi.FlowAuthorizationCode {
			m.Info.Auth.Status = "Waiting for you to sign in in the browser..."
		}
		return m, form.tokenCmd(m.HTTPClient, envVars)
	}
	return m, cmd
}

// applyOAuthToken stores a received token. The popup may have been closed in
// the meantime, so the outcome goes to the status bar as well.
func (m Model) applyOAuthToken(msg oauthTokenMsg) Model {
	row, ok := m.authRow(msg.scheme)
	status := "Token stored for " + row.Label
	if !ok {
		status = "The token was dropped, its spec is gone"
	} else if msg.err != nil {
		status = "No token for " + row.Label + ": " + msg.err.Error()
	} else if m.Store != nil {
		if err := m.Store.SetCredential(msg.scheme, msg.token); err != nil {
			status = err.Error()
		}
	}
	m.Info.Auth.Status = status
	m.Notice = status
	return m
}
