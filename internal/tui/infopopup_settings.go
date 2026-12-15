package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/storage"
)

// settingsPanelState backs the info popup's SETTINGS section: how requests
// are sent, per collection.
type settingsPanelState struct {
	Cursor  int
	Editing bool
	Input   textinput.Model
	Status  string
}

// setting is one row. A setting without set is a switch.
type setting struct {
	label, hint string
	get         func(storage.Settings) string
	set         func(*storage.Settings, string) error
	toggle      func(*storage.Settings)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func textSetting(label, hint string, field func(*storage.Settings) *string) setting {
	return setting{
		label: label, hint: hint,
		get: func(s storage.Settings) string { return *field(&s) },
		set: func(s *storage.Settings, value string) error {
			*field(s) = value
			return nil
		},
	}
}

var settings = []setting{
	{
		label: "Timeout", hint: fmt.Sprintf("seconds, default %d", int(request.DefaultTimeout.Seconds())),
		get: func(s storage.Settings) string {
			if s.TimeoutSeconds == 0 {
				return ""
			}
			return strconv.Itoa(s.TimeoutSeconds)
		},
		set: func(s *storage.Settings, value string) error {
			if value == "" {
				s.TimeoutSeconds = 0
				return nil
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 24*60*60 {
				return fmt.Errorf("timeout must be a number of seconds")
			}
			s.TimeoutSeconds = n
			return nil
		},
	},
	{
		label: "Follow redirects",
		get:   func(s storage.Settings) string { return yesNo(!s.NoRedirects) }, toggle: func(s *storage.Settings) { s.NoRedirects = !s.NoRedirects },
	},
	textSetting("Proxy", `URL or "none", default from HTTP_PROXY / HTTPS_PROXY`, func(s *storage.Settings) *string { return &s.Proxy }),
	{
		label: "Verify TLS",
		get:   func(s storage.Settings) string { return yesNo(!s.InsecureTLS) }, toggle: func(s *storage.Settings) { s.InsecureTLS = !s.InsecureTLS },
	},
	textSetting("CA certificate", "PEM file, trusted in addition to the system's", func(s *storage.Settings) *string { return &s.CACert }),
	textSetting("Client certificate", "PEM file for mutual TLS", func(s *storage.Settings) *string { return &s.ClientCert }),
	textSetting("Client key", "PEM file, if not in the certificate's", func(s *storage.Settings) *string { return &s.ClientKey }),
}

// Update handles a key; changed means current has to be saved.
func (p settingsPanelState) Update(msg tea.KeyMsg, current storage.Settings) (next settingsPanelState, updated storage.Settings, changed bool, cmd tea.Cmd) {
	row := settings[p.Cursor]
	key := msg.String()
	if p.Editing {
		switch key {
		case "esc":
			p.Editing = false
			return p, current, false, nil
		case "enter":
			if err := row.set(&current, strings.TrimSpace(p.Input.Value())); err != nil {
				p.Status = err.Error()
				return p, current, false, nil
			}
			p.Editing = false
			return p, current, true, nil
		}
		p.Input, cmd = p.Input.Update(msg)
		return p, current, false, cmd
	}
	switch key {
	case "j", "down":
		p.Cursor = min(p.Cursor+1, len(settings)-1)
	case "k", "up":
		p.Cursor = max(p.Cursor-1, 0)
	case "enter":
		if row.toggle != nil {
			row.toggle(&current)
			return p, current, true, nil
		}
		p.Editing, p.Status = true, ""
		p.Input = textinput.New()
		p.Input.Prompt = ""
		p.Input.SetValue(row.get(current))
		p.Input.Focus()
	}
	return p, current, false, nil
}

func (p settingsPanelState) View(current storage.Settings, active bool, width int) []string {
	title := boldStyle.Render("SETTINGS")
	if active {
		title = boldStyle.Foreground(activeBorderColor).Render("SETTINGS") + "  " +
			dimStyle.Render("Tab: switch  j/k: move  Enter: change  Esc: close")
	}
	lines := []string{title, dimStyle.Render(strings.Repeat("─", width))}
	for i, row := range settings {
		cursor, style := "  ", lipgloss.NewStyle()
		selected := active && i == p.Cursor
		if selected {
			cursor, style = cyanStyle.Render("> "), cyanStyle
		}
		value := row.get(current)
		switch {
		case selected && p.Editing:
			value = p.Input.View()
		case value == "":
			value = dimStyle.Render(row.hint)
		case row.label == "Verify TLS" && current.InsecureTLS:
			value = lipgloss.NewStyle().Foreground(color5xx).Render(value)
		default:
			value = lipgloss.NewStyle().Foreground(color2xx).Render(value)
		}
		lines = append(lines, cursor+style.Render(padRight(row.label, 20))+value)
	}
	if p.Status != "" {
		lines = append(lines, yellowStyle.Render("  "+p.Status))
	}
	return lines
}

func (m Model) handleSettingsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	panel, updated, changed, cmd := m.Info.Settings.Update(msg, m.Settings)
	m.Info.Settings = panel
	if !changed {
		return m, cmd
	}
	var saveErr error
	if m.Store != nil {
		updated, saveErr = m.Store.UpdateSettings(m.Settings, updated)
	}
	m.Settings = updated
	m.HTTPClient = request.ClientFor(updated)
	m.Info.Settings.Status = ""
	if err := request.CheckSettings(updated); err != nil {
		m.Info.Settings.Status = "Requests will fail: " + err.Error()
	}
	if saveErr != nil {
		m.Info.Settings.Status = saveErr.Error()
	}
	return m, cmd
}

// problemsPanelState backs the info popup's PROBLEMS section.
type problemsPanelState struct{ Scroll int }

func (p problemsPanelState) Update(key string, count int) problemsPanelState {
	switch key {
	case "j", "down":
		p.Scroll = min(p.Scroll+1, max(count-1, 0))
	case "k", "up":
		p.Scroll = max(p.Scroll-1, 0)
	}
	return p
}

func (p problemsPanelState) View(problems []string, active bool, width int) []string {
	title := fmt.Sprintf("SPEC PROBLEMS (%d)", len(problems))
	rule := dimStyle.Render(strings.Repeat("─", width))
	if !active {
		return []string{boldStyle.Render(title), rule}
	}
	lines := []string{boldStyle.Foreground(activeBorderColor).Render(title) + "  " + dimStyle.Render("Tab: switch  j/k: scroll  Esc: close"), rule}
	for _, problem := range problems[min(p.Scroll, len(problems)):] {
		lines = append(lines, yellowStyle.Render("- ")+problem)
	}
	return lines
}
