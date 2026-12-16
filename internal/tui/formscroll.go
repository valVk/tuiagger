package tui

import "strings"

// formScrollKey handles scrolling in try-it-out and the request builder,
// where the panel otherwise follows the selected row. After a request it
// shows the response instead, until a key takes it back to the form. done
// reports that there is nothing left to do for the key.
func (m Model) formScrollKey(key string) (next Model, done bool) {
	if m.viewerShown() && m.Viewer.Selecting {
		return m, false
	}
	switch {
	case key == "g":
		m.Viewer, _ = m.Viewer.handleKey(key)
		if m.Mode == ModeManual {
			m.Manual.ParamCursor, m.Manual.BodyFocused, m.Manual.HeaderTable.Focused = 0, false, false
		} else {
			m.TryIt.ParamCursor, m.TryIt.BodyFocused, m.TryIt.HeaderTable.Focused = 0, false, false
		}
		m.FreeScroll, m.RightScroll = true, 0
		return m, true
	case !m.FreeScroll || key == "e" || key == "esc":
		return m, false
	case strings.Contains(`JKGvyY/nNw=$\`, key):
		return m, false // for the response
	}
	// The first step only brings the form back: moving a row that was out of
	// sight would be a surprise.
	moved := m.RightScroll > 0 && (key == "j" || key == "k" || key == "down" || key == "up")
	m.FreeScroll, m.RightScroll = false, 0
	return m, moved
}

// showResponse scrolls to the response of a form, unless it is in sight.
func (m Model) showResponse() Model {
	if m.Mode == ModeBrowse || m.TryIt.BodyFocused && m.Mode == ModeTryIt || m.Manual.BodyFocused && m.Mode == ModeManual {
		return m
	}
	rightWidth, inner, visible := m.rightPanelLayout()
	start := m.RightScroll
	if m.Mode == ModeTryIt && !m.FreeScroll {
		lines, cursor := m.renderTryItLines(m.TryIt.Endpoint, inner)
		start = scrollToShow(cursor, start, visible, len(lines))
	}
	first := m.scrollToResponse()
	if first < start || min(m.rightPanelLineCount(rightWidth, inner), first+visible) > start+visible {
		m.FreeScroll, m.RightScroll = true, first
	}
	return m
}
