package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/storage"
)

// historyState backs the 'H' overlay listing executed requests, newest
// first.
type historyState struct {
	Entries []storage.HistoryEntry
	Cursor  int
	// Deleting asks whether to remove the entry under the cursor.
	Deleting bool
}

type historyResult int

const (
	historyNone historyResult = iota
	historyClosed
	historyOpened
	// historyRemoved means the entry that was under the cursor has to be
	// removed from the store.
	historyRemoved
)

func (h historyState) Update(key string) (historyState, historyResult) {
	if h.Deleting {
		switch key {
		case "n", "esc":
			h.Deleting = false
		case "y":
			h.Deleting = false
			h.Entries = append(h.Entries[:h.Cursor:h.Cursor], h.Entries[h.Cursor+1:]...)
			h.Cursor = min(h.Cursor, max(len(h.Entries)-1, 0))
			return h, historyRemoved
		}
		return h, historyNone
	}
	last := max(len(h.Entries)-1, 0)
	switch key {
	case "H", "esc":
		return h, historyClosed
	case "j", "down":
		h.Cursor = min(h.Cursor+1, last)
	case "k", "up":
		h.Cursor = max(h.Cursor-1, 0)
	case "g":
		h.Cursor = 0
	case "G":
		h.Cursor = last
	case "enter":
		if len(h.Entries) > 0 {
			return h, historyOpened
		}
	case "x":
		h.Deleting = len(h.Entries) > 0
	}
	return h, historyNone
}

func (h historyState) View(height, width int) string {
	inner := max(width-4, 20)
	rows := max(height-4, 1)
	title := boldStyle.Render("HISTORY") + dimStyle.Render(fmt.Sprintf(" %d", len(h.Entries))) +
		dimStyle.Render("  j/k: move  Enter: open in builder  x: delete  Esc: close")
	if h.Deleting {
		title = yellowStyle.Render("Delete the selected request from the history? y / n")
	}
	lines := []string{title, dimStyle.Render(strings.Repeat("─", inner))}
	if len(h.Entries) == 0 {
		lines = append(lines, dimStyle.Render("no requests executed yet"))
	}
	start := max(0, min(h.Cursor-rows/2, len(h.Entries)-rows))
	for i := start; i < len(h.Entries) && i < start+rows; i++ {
		e := h.Entries[i]
		when := e.Time
		if t, err := time.Parse(time.RFC3339, e.Time); err == nil {
			when = t.Local().Format("01-02 15:04:05")
		}
		status := strconv.Itoa(e.Status)
		if e.Status == 0 {
			status = "ERR"
		}
		target := e.URL
		if target == "" {
			target = e.Path
		}
		cursor, style := "  ", lipgloss.NewStyle()
		if i == h.Cursor {
			cursor, style = cyanStyle.Render("> "), cyanStyle
		}
		lines = append(lines, cursor+dimStyle.Render(when+"  ")+
			lipgloss.NewStyle().Foreground(responseStatusColor(e.Status)).Render(padRight(status, 5))+
			lipgloss.NewStyle().Foreground(MethodColor(e.Method)).Bold(true).Render(padRight(e.Method, 8))+
			style.Render(target)+dimStyle.Render(fmt.Sprintf("  %dms", e.TimeMs)))
	}
	return lipgloss.NewStyle().
		Width(width-2).
		Height(height).
		Padding(0, 1).
		BorderStyle(lipgloss.DoubleBorder()).
		BorderForeground(activeBorderColor).
		Render(strings.Join(clipLines(lines, inner), "\n"))
}

func (m Model) enterHistory() Model {
	m.ShowHistory = true
	m.History = historyState{}
	if m.Store != nil {
		m.History.Entries = m.Store.LoadHistory().Entries
	}
	return m
}

func (m Model) handleHistoryKey(key string) (tea.Model, tea.Cmd) {
	var result historyResult
	before := m.History
	m.History, result = m.History.Update(key)
	switch result {
	case historyClosed:
		m.ShowHistory = false
	case historyOpened:
		m.ShowHistory = false
		return m.enterManual(newManualState().withRequest(m.History.Entries[m.History.Cursor].ManualRequestState)), nil
	case historyRemoved:
		if err := m.Store.RemoveHistory(before.Entries[before.Cursor]); err != nil {
			m.History = before
			m = m.reportSave(err)
		}
	}
	return m, nil
}
