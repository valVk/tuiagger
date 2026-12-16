package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

// serversPanelState backs the info popup's SERVERS section — matches
// useServersKeyboard.ts. A nested widget under infoPopupState (see
// infopopup.go), not a Mode-routed component itself — same convention as
// headerTableState (headertable.go): richer, section-specific signatures
// rather than a bare tea.Msg entry point.
type serversPanelState struct {
	Cursor int

	// Editing is a URL the user adds or changes, in the collection ID. Old
	// is "" for a new one.
	Editing bool
	ID      string
	Old     string
	Input   textinput.Model

	// Deleting is the row waiting for a confirmation, if any.
	Deleting *serverRow
	Status   string
}

// handleServersKey handles the SERVERS section, except for moving.
func (m Model) handleServersKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	s, key := &m.Info.Servers, msg.String()
	if s.Editing {
		switch key {
		case "enter", "esc":
			return m.saveServer(key == "esc"), nil
		}
		var cmd tea.Cmd
		s.Input, cmd = s.Input.Update(msg)
		return m, cmd
	}
	if row := s.Deleting; row != nil {
		switch key {
		case "n", "esc":
			s.Deleting = nil
		case "y":
			s.Deleting = nil
			next, err := m.changeServers(row.ID, func(c *storage.Collection) {
				c.Servers = slices.DeleteFunc(slices.Clone(c.Servers), func(url string) bool { return url == row.URL })
				if c.CustomServer == row.URL {
					c.CustomServer = ""
				}
			})
			next.Info.Servers.Cursor = min(next.Info.Servers.Cursor, len(next.serverRows())-1)
			if err != nil {
				next.Info.Servers.Status = err.Error()
			}
			return next, nil
		}
		return m, nil
	}

	rows := m.serverRows()
	row := rows[min(s.Cursor, len(rows)-1)]
	s.Status = ""
	switch key {
	case "enter":
		m.ShowInfo = false
		return m.selectServer(row), nil
	case "o", "i", "a":
		if key != "o" && !row.Custom {
			s.Status = "This server comes from the spec. o adds one of your own."
			return m, nil
		}
		s.Editing, s.ID, s.Old = true, row.ID, ""
		if key != "o" {
			s.Old = row.URL
		}
		s.Input = startInsert(newCellInput(), s.Old, key)
	case "x":
		if !row.Custom {
			s.Status = "This server comes from the spec and can't be deleted."
			return m, nil
		}
		s.Deleting = &row
	}
	return m, nil
}

// saveServer adds or changes the server being edited and selects it. One
// without a URL is dropped; leave also gives up an invalid one.
func (m Model) saveServer(leave bool) Model {
	s := &m.Info.Servers
	s.Status = ""
	if strings.TrimSpace(s.Input.Value()) == "" {
		s.Editing = false
		return m
	}
	url, err := runner.ServerURL(s.Input.Value())
	if err != nil {
		s.Editing, s.Status = !leave, "Not saved: "+err.Error()
		return m
	}
	id, old := s.ID, s.Old
	m, err = m.changeServers(id, func(c *storage.Collection) {
		c.Servers = slices.Clone(c.Servers)
		i := slices.Index(c.Servers, old)
		switch {
		case slices.Contains(c.Servers, url):
		case old != "" && i >= 0:
			c.Servers[i] = url
		default:
			c.Servers = append(c.Servers, url)
		}
		if old == "" || c.CustomServer == old {
			c.CustomServer = url
		}
	})
	s = &m.Info.Servers
	if err != nil {
		s.Editing, s.Status = !leave, err.Error()
		return m
	}
	s.Editing = false
	if i := slices.IndexFunc(m.serverRows(), func(r serverRow) bool { return r.Custom && r.ID == id && r.URL == url }); i >= 0 {
		s.Cursor = i
	}
	return m
}

func (s serversPanelState) View(servers []serverRow, active bool, width int) []string {
	title := boldStyle.Render("SERVERS")
	if active {
		title = boldStyle.Foreground(activeBorderColor).Render("SERVERS") + "  " +
			dimStyle.Render("j/k: move  Enter: select  o: add  Esc: close")
	}
	lines := []string{title, dimStyle.Render(strings.Repeat("─", width))}
	for i, srv := range servers {
		if srv.Heading != "" {
			lines = append(lines, yellowStyle.Render(srv.Heading))
		}
		cursor := "  "
		lineStyle := lipgloss.NewStyle()
		if active && i == s.Cursor {
			cursor = cyanStyle.Render("> ")
			lineStyle = cyanStyle
		}
		selected := srv.Active
		urlStyle := lineStyle
		if selected {
			urlStyle = urlStyle.Bold(true)
		}
		line := cursor + urlStyle.Render(srv.URL)
		changing := s.Editing && srv.Custom && s.Old == srv.URL && s.ID == srv.ID
		if changing {
			line = cursor + inputView(s.Input, width-2)
			srv.Description, selected = "", false
		}
		if srv.Custom && active && i == s.Cursor && !changing {
			srv.Description += "  i: edit  x: del"
		}
		if srv.Description != "" {
			line += dimStyle.Render("  " + srv.Description)
		}
		if selected {
			line += lipgloss.NewStyle().Foreground(color2xx).Render("  active")
		}
		lines = append(lines, line)
		for _, v := range srv.Variables {
			text := "{" + v.Name + "} default " + v.Default
			if len(v.Enum) > 0 {
				text += ", one of " + strings.Join(v.Enum, " | ")
			}
			line := dimStyle.Render("      " + text + "  (override with a variable)")
			if value := srv.Values[v.Name]; value != "" {
				line = "      {" + v.Name + "} = " + request.Printable(value)
				if len(v.Enum) > 0 && !slices.Contains(v.Enum, request.Interpolate(value, srv.Values)) {
					line += yellowStyle.Render("  not listed in the spec: " + strings.Join(v.Enum, " | "))
				}
			}
			lines = append(lines, line)
		}
		if d := s.Deleting; d != nil && srv.Custom && d.URL == srv.URL && d.ID == srv.ID {
			lines = append(lines, yellowStyle.Render("    Delete this server? y / n"))
		}
		if lastOfSpec := i == len(servers)-1 || servers[i+1].ID != srv.ID; s.Editing && s.Old == "" && s.ID == srv.ID && lastOfSpec {
			lines = append(lines, cyanStyle.Render("+ ")+inputView(s.Input, width-2))
		}
	}
	if s.Status != "" {
		lines = append(lines, yellowStyle.Render("  "+s.Status))
	}
	return lines
}
