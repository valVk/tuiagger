package tui

import (
	"maps"
	"slices"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

// handleBrowseKey is browse mode's Update — kept as a Model method rather
// than a value-type component (same call as TryIt/Manual/LeftPanel, see
// their doc comments): TagDeleteConfirm/ActivePanel/Viewer are root-shared
// state, not something a self-contained Browse value could own without
// duplicating it. Only reached once every other mode's own Update has
// already returned (see handleKey's Mode switch) — everything below is
// unconditionally browse-only, matching useAppKeyboard.ts's browse-mode
// handler.
func (m Model) handleBrowseKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// R/D on a custom tag, E/D on a saved request, and 'e' quick-execute all
	// work regardless of which panel is active, matching
	// useAppKeyboard.ts's browse-mode handler (checked ahead of h/l/j/k
	// navigation) — 'e' in particular is bound in a useInput with
	// isActive: mode === 'browse' only, no panel check, so it must work
	// from the left panel too, not just after pressing 'l' first.
	if item := m.selectedItem(); item != nil {
		switch {
		case key == "R" && m.canRename(*item):
			if item.Type == ItemCollection {
				return m.enterCollectionPrompt(promptRenameCollection, item.CollectionID, item.Collection.Name), nil
			}
			return m.enterRenameTag(item.group()), nil
		case key == "D" && m.canRename(*item):
			confirm := *item
			m.DeleteConfirm = &confirm
			return m, nil
		case key == "a" && item.Type == ItemCollection:
			return m.enterCollectionAuth(item.Collection), nil
		case key == "a" && item.Type == ItemMain:
			return m.enterMainAuth(), nil
		case key == "s" && item.Type == ItemMain:
			if n := len(m.Spec.Spec.Servers); n > 1 {
				m.SelectedServer = (m.SelectedServer + 1) % n
			} else {
				m.Notice = m.mainTitle() + " has no other servers"
			}
			return m, nil
		case key == "s" && item.Type == ItemCollection:
			return m.cycleCollectionServer(item.Collection), nil
		case key == "V" && item.Type == ItemCollection:
			return m, editVariablesCmd(item.Collection)
		case key == "E" && item.Type == ItemSavedRequest:
			return m.enterManualEdit(item.SavedRequest), nil
		case key == "D" && item.Type == ItemSavedRequest:
			return m.confirmDeleteRequest(item.SavedRequest), nil
		case item.Type == ItemEndpoint && item.Endpoint.Webhook && (key == "e" || key == "t"):
			m.Notice = "Webhooks are sent by the API, there is nothing to call"
			return m, nil
		case key == "e" && item.Type == ItemEndpoint:
			return m.quickExecute(item.Endpoint)
		case key == "e" && item.Type == ItemSavedRequest:
			return m.savedRequestExecute(item.SavedRequest)
		case key == "A" && item.Type == ItemEndpoint:
			return m.cycleAccept(item.Endpoint), nil
		case (key == "<" || key == ">") && (item.Type == ItemEndpoint || item.Type == ItemSavedRequest):
			return m, m.editScriptCmd(key)
		}
	}

	switch key {
	case "ctrl+r":
		if c := m.collection(m.currentCollectionID()); c != nil && c.Spec != "" {
			m.Notice = "Updating " + c.Name + "..."
			return m, importCmd(m.Store, m.Origin, []string{c.Source})
		}
		m.SpecLoading = true
		return m, m.reloadCmd()
	case "?":
		m.ShowHelp = true
		m.Help = helpPopupState{}
		return m, nil
	case "i":
		return m.enterInfo(), nil
	case "h", "left":
		m.ActivePanel = PanelLeft
		return m, nil
	case "l", "right":
		m.ActivePanel = PanelRight
		return m, nil
	case "[":
		m.LeftExpanded = !m.LeftExpanded
		return m, nil
	case "t":
		if item := m.selectedItem(); item != nil && item.Type == ItemEndpoint {
			return m.enterTryIt(), nil
		}
		return m, nil
	case "m":
		return m.enterManualNew(), nil
	case "P":
		return m.enterManualNew(), pasteCurlCmd
	case "I":
		return m.enterCollectionPrompt(promptImport, "", ""), nil
	case "H":
		return m.enterHistory(), nil
	case "f":
		return m.enterSearch(), nil
	case "S":
		spec, _ := m.specOf(m.currentCollectionID())
		if spec.Spec.Components == nil || len(spec.Spec.Components.Schemas) == 0 {
			m.Notice = "This spec defines no schemas"
			return m, nil
		}
		m.ShowSchemas = true
		m.Schemas = newSchemaBrowserState(spec.Spec.Components)
		return m, nil
	case "esc":
		if m.ActivePanel == PanelLeft && m.Search.Query != "" {
			return m.clearSearch(), nil
		}
	}

	if m.ActivePanel == PanelLeft {
		return m.handleLeftPanelKey(key)
	}

	next, cmd, handled := m.handleViewerKey(key)
	if handled {
		return next, cmd
	}
	m = next

	return m.handleRightPanelKey(key)
}

// handleRightPanelKey handles plain scroll/tab-cycle keys once nothing
// above (item actions, response-viewer keys) has already claimed the
// keystroke.
func (m Model) handleRightPanelKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "j", "down":
		m.RightScroll++
		m.RightScroll = m.clampRightScroll()
		return m, nil
	case "k", "up":
		m.RightScroll = max(0, m.RightScroll-1)
		return m, nil
	case "g":
		m.RightScroll = 0
		return m, nil
	case "/":
		if item := m.selectedItem(); item != nil && item.Type == ItemEndpoint {
			codes := sortedResponseCodes(item.Endpoint)
			if len(codes) > 0 {
				m.ResponseTab = (m.ResponseTab + 1) % len(codes)
			}
		}
		return m, nil
	}
	return m, nil
}

func sortedResponseCodes(ep *openapi.ParsedEndpoint) []string {
	var codes []string
	for _, r := range ep.Operation.Responses {
		codes = append(codes, r.Status)
	}
	sort.Strings(codes)
	return codes
}

// renderTagLines is browse mode's View for a selected tag row: its
// endpoint list, matching RightPanel.tsx's tag-selected branch.
func (m Model) renderTagLines(group listGroup, width int) []string {
	tagName := group.Tag
	desc := " — Enter: expand/collapse"
	if m.canRename(FlatListItem{Type: ItemTag, CollectionID: group.CollectionID, TagName: tagName}) {
		desc += "  R: rename  D: delete"
	}
	lines := []string{boldStyle.Render(tagName), dimStyle.Render(desc), ""}
	spec, endpoints := m.Spec, m.EndpointsByTag[tagName]
	if group.CollectionID != "" {
		endpoints = m.Specs[group.CollectionID].endpoints[tagName]
		if own := m.Specs[group.CollectionID].ParsedSpec; own != nil {
			spec = own
		}
	}
	for _, t := range spec.Spec.Tags {
		if t.Name == tagName && t.Description != "" {
			lines = append(append(lines, renderMarkdown(t.Description, width)...), "")
		}
	}
	for _, ep := range endpoints {
		methodStyle := lipgloss.NewStyle().Foreground(MethodColor(string(ep.Method))).Bold(true)
		lines = append(lines, methodStyle.Render(padRight(strings.ToUpper(string(ep.Method)), 7))+truncate(ep.Path, max(width-8, 4)))
	}
	return append(lines, renderSavedList(m.SavedRequestsByTag[group], width)...)
}

// renderEndpointLines is browse mode's View for a selected endpoint: the
// read-only doc display (summary/description/parameters/body/responses),
// matching RightPanel.tsx's default (non-try-it) branch.
func (m Model) renderEndpointLines(ep *openapi.ParsedEndpoint, active bool, width int) []string {
	op := ep.Operation
	var lines []string

	lines = append(lines, MethodBadge(string(ep.Method))+" "+boldStyle.Render(ep.Path))
	lines = append(lines, dimStyle.Render(strings.Repeat("─", width)))

	// No blank line before this banner — RightPanel.tsx's Box has no
	// marginTop, sitting directly under the heading's border-bottom (same
	// fix as the try-it-out button row, see renderTryItLines).
	saved := ""
	if m.Store != nil {
		if o := m.Store.GetEndpointOverride(string(ep.Method), overridePath(ep)); o != nil {
			saved = yellowStyle.Render(" *saved params")
		}
	}
	// Matches RightPanel.tsx's hand-composed banner exactly — brackets
	// touch directly ("][", no gap between the two buttons, unlike every
	// other button row in the app which goes through renderButtons' " "
	// join) and "*saved params" sits inside the second bracket.
	banner := dimStyle.Render("[ ") + cyanStyle.Render("Try it out (t)") + dimStyle.Render(" ][ ") +
		greenBoldStyle.Render("Quick execute (e)") + saved + dimStyle.Render(" ]")
	if ep.Webhook {
		banner = dimStyle.Render("webhook: sent by the API to you")
	}
	lines = append(lines, lipgloss.NewStyle().Width(width).Align(lipgloss.Right).Render(banner))

	if op.Summary != "" {
		lines = append(lines, boldStyle.Render(op.Summary))
	}
	if op.Description != "" {
		lines = append(lines, renderMarkdown(op.Description, width)...)
	}
	if op.Deprecated {
		lines = append(lines, yellowStyle.Bold(true).Render("DEPRECATED"))
	}
	lines = append(lines, m.renderOperationMeta(ep)...)
	if m.Store != nil {
		if o := m.Store.GetEndpointOverride(string(ep.Method), overridePath(ep)); o != nil {
			lines = append(lines, renderExtras(o.Extras)...)
		}
	}

	if len(op.Parameters) > 0 {
		lines = append(lines, "", boldStyle.Render("PARAMETERS"))
		lines = append(lines, paramTableHeader())
		lines = append(lines, dimStyle.Render(strings.Repeat("─", width)))
		for _, p := range sortedParameters(op.Parameters) {
			lines = append(lines, renderParamRow(paramRowState{param: p}, width)...)
		}
	}

	if op.RequestBody != nil {
		heading := boldStyle.Render("BODY") + " " + dimStyle.Render(contentTypesOf(op.RequestBody.Content))
		if op.RequestBody.Required {
			heading += lipgloss.NewStyle().Foreground(color5xx).Render(" *")
		}
		lines = append(lines, "", heading)
		// Matches RightPanel.tsx's non-try-it BODY block: a saved override's
		// actual body (green, 1-space indent) takes priority over the plain
		// schema shape (dim) — a leftover try-it-out session's body is
		// visible from browse mode too, not just while try-it is open.
		savedBody := ""
		if m.Store != nil {
			if o := m.Store.GetEndpointOverride(string(ep.Method), overridePath(ep)); o != nil {
				savedBody = o.Body
			}
		}
		bodyStyle := lipgloss.NewStyle().Foreground(color2xx)
		switch {
		case savedBody != "":
			for l := range strings.SplitSeq(savedBody, "\n") {
				lines = append(lines, " "+bodyStyle.Render(l))
			}
		default:
			if schema := firstSchema(op.RequestBody.Content); schema != nil {
				for l := range strings.SplitSeq(openapi.FormatSchema(schema, 0), "\n") {
					lines = append(lines, " "+colorizeSchemaLine(l))
				}
			}
		}
	}

	lines = append(lines, renderResponseTabs(op, m.ResponseTab, active, m.acceptFor(ep))...)
	lines = append(lines, m.renderResponseBlock(width)...)

	return lines
}

// renderOperationMeta lists the operation's secondary facts, one per line.
func (m Model) renderOperationMeta(ep *openapi.ParsedEndpoint) []string {
	op := ep.Operation
	var lines []string
	add := func(label, value string) {
		if value != "" {
			lines = append(lines, dimStyle.Render(label+": ")+value)
		}
	}
	add("operationId", op.OperationID)
	add("auth", m.describeSecurity(ep))
	if len(op.Servers) > 0 {
		add("server", runner.ResolveBaseURL(op.Servers, 0, m.variables(ep.CollectionID)))
	}
	if op.ExternalDocs != nil {
		add("docs", op.ExternalDocs.URL)
	}
	for _, cb := range op.Callbacks {
		add("callback", cb)
	}
	for _, x := range op.Extensions {
		add(x.Name, x.Value)
	}
	return lines
}

// describeSecurity names the schemes an operation accepts ("a + b" for both
// together, "or" between alternatives) and whether a credential is set.
func (m Model) describeSecurity(ep *openapi.ParsedEndpoint) string {
	requirements := ep.Operation.Security
	if c := m.collection(ep.CollectionID); c != nil && c.Auth != nil && !isPublic(ep.Operation) {
		return m.describeAuth(storage.ManualRequestState{CollectionID: c.ID})
	}
	if requirements == nil {
		spec, _ := m.specOf(ep.CollectionID)
		requirements = spec.Spec.Security
	}
	var alternatives []string
	for _, r := range requirements {
		if len(r) == 0 {
			alternatives = append(alternatives, "none")
			continue
		}
		var schemes []string
		for _, name := range slices.Sorted(maps.Keys(r)) {
			schemes = append(schemes, name+" ("+m.credentialNote(ep.CollectionID, name)+")")
		}
		alternatives = append(alternatives, strings.Join(schemes, " + "))
	}
	return strings.Join(alternatives, " or ")
}

// renderSavedRequestLines is browse mode's View for a saved request: what
// will be sent, followed by the last response.
func (m Model) renderSavedRequestLines(sr *storage.SavedRequest, width int) []string {
	banner := dimStyle.Render("[ ") + greenBoldStyle.Render("Execute (e)") + dimStyle.Render(" ][ ") +
		cyanStyle.Render("Edit (E)") + dimStyle.Render(" ][ Delete (D) ]")
	lines := []string{
		MethodBadge(sr.Method) + " " + boldStyle.Render(sr.Path),
		dimStyle.Render(strings.Repeat("─", width)),
		lipgloss.NewStyle().Width(width).Align(lipgloss.Right).Render(banner),
		boldStyle.Render(sr.Name),
	}
	if sr.Auth != nil || sr.CollectionID != "" {
		lines = append(lines, dimStyle.Render("auth: ")+m.describeAuth(sr.ManualRequestState))
	}
	lines = append(lines, renderExtras(sr.Extras)...)
	section := func(title string, pairs []storage.KeyValuePair) {
		if len(pairs) == 0 {
			return
		}
		lines = append(lines, "", boldStyle.Render(title))
		for _, p := range pairs {
			line := dimStyle.Render(p.Key+": ") + p.Value
			if !p.Enabled {
				line = dimStyle.Strikethrough(true).Render(p.Key + ": " + p.Value)
			}
			lines = append(lines, line)
		}
	}
	section("HEADERS", sr.Headers)
	section("PARAMETERS", slices.Concat(sr.PathParams, sr.QueryParams))
	if sr.Body != "" && request.AllowsBody(sr.Method) {
		lines = append(lines, "", boldStyle.Render("BODY")+" "+dimStyle.Render(manualSelectedContentType(indexOfContentType(sr.ContentType))))
		for l := range strings.SplitSeq(sr.Body, "\n") {
			lines = append(lines, " "+l)
		}
	}
	return append(lines, m.renderResponseBlock(width)...)
}
