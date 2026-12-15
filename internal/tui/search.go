package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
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
	if m.Search.Query == "" {
		m.FlatList = buildFlatList(m.AllTags, m.EndpointsByTag, m.SavedRequestsByTag, m.ExpandedTags)
		return m
	}

	terms := strings.Fields(strings.ToLower(m.Search.Query))
	endpoints := map[string][]openapi.ParsedEndpoint{}
	saved := map[string][]storage.SavedRequest{}
	expanded := map[string]bool{}
	var tags []string
	for _, tag := range m.AllTags {
		for _, ep := range m.EndpointsByTag[tag] {
			if matchesAll(terms, tag, string(ep.Method), ep.Path, ep.Operation.Summary, ep.Operation.OperationID) {
				endpoints[tag] = append(endpoints[tag], ep)
			}
		}
		for _, sr := range m.SavedRequestsByTag[tag] {
			if matchesAll(terms, tag, sr.Method, sr.Path, sr.Name) {
				saved[tag] = append(saved[tag], sr)
			}
		}
		if len(endpoints[tag])+len(saved[tag]) > 0 {
			tags = append(tags, tag)
			expanded[tag] = true
		}
	}
	m.FlatList = buildFlatList(tags, endpoints, saved, expanded)
	return m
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
	if keep.Type != ItemTag && !m.ExpandedTags[keep.TagName] {
		m.toggleTag(keep.TagName)
	}
	m = m.rebuildFlatList()
	m.LeftIndex = 0
	for i, item := range m.FlatList {
		if item.ID == keep.ID && item.TagName == keep.TagName {
			m.LeftIndex = i
			break
		}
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
		// Select the first hit rather than the tag heading above it.
		if query != "" && len(m.FlatList) > 1 {
			m.LeftIndex = 1
		}
	}
	return m, cmd
}
