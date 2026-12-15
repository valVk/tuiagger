package tui

import (
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
)

// searchState backs the left panel's 'f' filter. Query applies whenever it
// is non-empty; Typing only says whether the input currently has focus.
type searchState struct {
	Query  string
	Typing bool
	Input  textinput.Model
}

// rebuildFlatList recomputes the left panel's rows from the current tags,
// expansion and search query.
func (m Model) rebuildFlatList() Model {
	content, expanded := m.listContent(), m.ExpandedTags
	if m.Search.Query != "" {
		content, expanded = content.matching(strings.Fields(strings.ToLower(m.Search.Query)))
	}
	m.FlatList = content.rows(expanded)
	return m
}

func (m Model) listContent() listContent {
	endpoints := map[listGroup][]openapi.ParsedEndpoint{}
	for tag, list := range m.EndpointsByTag {
		endpoints[listGroup{Tag: tag}] = list
	}
	for id, spec := range m.Specs {
		for tag, list := range spec.endpoints {
			endpoints[listGroup{id, tag}] = list
		}
	}
	main := ""
	if m.grouped() {
		main = m.mainTitle()
	}
	return listContent{Main: main, Tags: m.AllTags, Endpoints: endpoints, Saved: m.SavedRequestsByTag, Collections: m.Collections, Folders: m.Folders}
}

// grouped reports whether the main spec has a row of its own. Without
// collections to tell it from, its tags are at the top level.
func (m Model) grouped() bool { return len(m.Collections) > 0 && len(m.AllTags) > 0 }

func (m Model) mainTitle() string {
	if title := strings.TrimSpace(request.Printable(m.Spec.Spec.Info.Title)); title != "" {
		return title
	}
	return "API"
}

// matchesAll reports whether every term occurs in at least one field, so
// "post user" finds POST /user regardless of order.
func matchesAll(terms []string, fields ...string) bool {
	haystack := strings.ToLower(strings.Join(fields, "\n"))
	for _, t := range terms {
		if !strings.Contains(haystack, t) {
			return false
		}
	}
	return true
}

func (m Model) enterSearch() Model {
	m.ActivePanel = PanelLeft
	m.Search.Input = textinput.New()
	m.Search.Input.Prompt = "/ "
	m.Search.Input.Placeholder = "path, method, summary, tag"
	m.Search.Input.SetValue(m.Search.Query)
	m.Search.Input.CursorEnd()
	m.Search.Input.Focus()
	m.Search.Typing = true
	return m
}

// clearSearch restores the full list with the same item still selected,
// expanding its tag if needed.
func (m Model) clearSearch() Model {
	selected := m.selectedItem()
	m.Search = searchState{}
	if selected == nil {
		m = m.rebuildFlatList()
		m.LeftIndex = 0
		return m
	}
	keep := *selected
	m.LeftIndex = 0
	return m.reveal(keep)
}

// reveal selects a row, expanding the groups it is in.
func (m Model) reveal(row FlatListItem) Model {
	expanded := maps.Clone(m.ExpandedTags)
	if row.Type != ItemCollection && row.Type != ItemMain {
		expanded[listGroup{CollectionID: row.CollectionID}] = true
	}
	if row.Type == ItemEndpoint || row.Type == ItemSavedRequest {
		expanded[row.group()] = true
	}
	m.ExpandedTags = expanded
	m = m.rebuildFlatList()
	if i := slices.IndexFunc(m.FlatList, func(item FlatListItem) bool { return item.ID == row.ID && item.group() == row.group() }); i >= 0 {
		m.LeftIndex = i
	}
	return m
}

// handleSearchKey owns the keyboard while the query is being typed. Arrows
// still move the selection, so a result can be picked without leaving the
// input first.
func (m Model) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return m.clearSearch(), nil
	case "enter":
		m.Search.Typing = false
		m.Search.Input.Blur()
		if m.Search.Query == "" {
			return m.clearSearch(), nil
		}
		return m, nil
	case "up", "down":
		return m.handleLeftPanelKey(msg.String())
	}
	var cmd tea.Cmd
	m.Search.Input, cmd = m.Search.Input.Update(msg)
	if query := strings.TrimSpace(m.Search.Input.Value()); query != m.Search.Query {
		m.Search.Query = query
		m = m.rebuildFlatList()
		m.LeftIndex, m.RightScroll, m.ResponseTab = 0, 0, 0
		// Select the first hit rather than the headings above it.
		if query != "" {
			m.LeftIndex = max(slices.IndexFunc(m.FlatList, func(item FlatListItem) bool {
				return item.Type == ItemEndpoint || item.Type == ItemSavedRequest
			}), 0)
		}
	}
	return m, cmd
}
