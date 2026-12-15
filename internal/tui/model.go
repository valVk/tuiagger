// Package tui is the root Bubbletea model: a single Update dispatches every
// key to a state transition, replacing the TS app's 9 independently
// duplicated keyboard hooks with one place input becomes state (see the
// tuiagger-dev-go skill for why this is the point of the rewrite, not
// incidental to it).
package tui

import (
	"context"
	"maps"
	"slices"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

type ActivePanel int

const (
	PanelLeft ActivePanel = iota
	PanelRight
)

type Mode int

const (
	ModeBrowse Mode = iota
	ModeTryIt
	ModeManual
	ModeRenameTag
	ModeCollectionPrompt // see collectionPromptState
)

type Model struct {
	Spec           *openapi.ParsedSpec
	CollectionName string
	SelectedServer int
	// FreeScroll shows a form at RightScroll rather than at its selected row;
	// see formScrollKey.
	FreeScroll bool

	AllTags            []string
	EndpointsByTag     map[string][]openapi.ParsedEndpoint
	SavedRequests      []storage.SavedRequest
	SavedRequestsByTag map[listGroup][]storage.SavedRequest
	CustomTags         []storage.CustomTag
	ExpandedTags       map[listGroup]bool
	Collections        []storage.Collection
	Folders            map[string][]string // by collection id
	// Specs are the collections' loaded specs, by collection id. Spec is
	// the project's main one.
	Specs    map[string]collectionSpec
	FlatList []FlatListItem

	ActivePanel ActivePanel
	LeftIndex   int
	RightScroll int
	ResponseTab int // index into the selected endpoint's sorted response codes

	Mode             Mode
	TryIt            tryItState
	Manual           manualState
	RenameTag        renameTagState
	DeleteConfirm    *FlatListItem // what 'D' was pressed on, until it is confirmed
	CollectionPrompt collectionPromptState
	CollectionAuth   collectionAuthState

	Loading bool
	Viewer  responseViewer
	// requestSeq numbers requests, so that a cancelled one's result can be
	// told from the current one's.
	requestSeq    int
	cancelRequest context.CancelFunc

	// Accept holds the response content type picked per endpoint.
	Accept map[string]string

	// Settings is what HTTPClient was built from.
	Settings storage.Settings

	HTTPClient request.HTTPClient
	Store      *storage.Store

	LeftExpanded bool // '[' toggles 30% <-> 50% left panel width, matching App.tsx

	ShowHelp bool
	Help     helpPopupState

	ShowInfo bool
	Info     infoPopupState

	Search searchState

	ShowSchemas bool
	Schemas     schemaBrowserState

	ShowHistory bool
	History     historyState

	// Notice is a one-off message shown in the status bar until the next
	// keypress.
	Notice string

	// Source is the collection/path/URL the spec was loaded from, kept for
	// Ctrl+R reload (re-runs openapi.ParseOpenAPISpec against it).
	Source string
	// Origin is where an imported collection's spec is updated from; Source
	// is then its local copy.
	Origin      string
	SpecLoading bool
	SpecError   string

	Width, Height int
	Quitting      bool
}

// New builds the initial Model with every tag collapsed. Deliberate
// divergence from TS's usePanelNavigation.ts, which starts with every tag
// expanded (`useState(() => new Set(allTags))`) — a large spec otherwise
// dumps every endpoint into view on first launch instead of just its tags.
func New(spec *openapi.ParsedSpec, collectionName string) Model {
	endpointsByTag := openapi.GetEndpointsByTag(spec.Endpoints)
	m := Model{
		Spec:           spec,
		CollectionName: collectionName,
		AllTags:        spec.Tags,
		EndpointsByTag: endpointsByTag,
		ExpandedTags:   make(map[listGroup]bool, len(spec.Tags)),
		ActivePanel:    PanelLeft,
		Accept:         map[string]string{},
	}
	return m.rebuildFlatList()
}

// WithServices injects the HTTP client and persistence store — split from
// New so tests can build a Model without a real store/client when neither
// is exercised.
func (m Model) WithServices(client request.HTTPClient, store *storage.Store) Model {
	m.HTTPClient = client
	m.Store = store
	if store != nil {
		m.Settings = store.LoadSettings()
	}
	return m.refreshSavedRequests()
}

// refreshSavedRequests reloads saved requests/custom tags from disk and
// recomputes AllTags/FlatList, matching useSavedRequests.ts's store-backed
// getAllTags — called after any CRUD on saved requests or custom tags.
// reportSave shows why something could not be stored.
func (m Model) reportSave(err error) Model {
	if err != nil {
		m.Notice = err.Error()
	}
	return m
}

func (m Model) refreshSavedRequests() Model {
	if m.Store == nil {
		return m
	}
	wasGrouped := m.grouped()
	store := m.Store.LoadSavedRequests()
	m.SavedRequests = store.Requests
	m.CustomTags = store.CustomTags
	m.SavedRequestsByTag = groupByTag(store.Requests)
	m.AllTags = computeAllTags(m.Spec.Tags, store.CustomTags, store.Requests)
	m.Collections = store.Collections
	m = m.loadSpecs()
	m.Folders = computeFolders(m.Specs, store.CustomTags, store.Requests)
	selected := m.selectedItem()
	if m.grouped() && !wasGrouped && selected != nil && (selected.Type == ItemEndpoint || selected.Type == ItemSavedRequest) {
		// The main spec just got a row of its own; don't hide the selection.
		m.ExpandedTags = maps.Clone(m.ExpandedTags)
		m.ExpandedTags[listGroup{}] = true
	}
	m = m.rebuildFlatList()
	m.LeftIndex = m.safeLeftIndex()
	// Another tuiagger may have added or removed rows above.
	if selected != nil {
		if i := slices.IndexFunc(m.FlatList, func(item FlatListItem) bool { return item.ID == selected.ID && item.group() == selected.group() }); i >= 0 {
			m.LeftIndex = i
		}
	}
	return m
}

func groupByTag(reqs []storage.SavedRequest) map[listGroup][]storage.SavedRequest {
	out := map[listGroup][]storage.SavedRequest{}
	for _, r := range reqs {
		group := listGroup{r.CollectionID, r.Tag}
		out[group] = append(out[group], r)
	}
	return out
}

// computeFolders lists the folders of each collection, by its id: its
// spec's tags, then custom ones.
func computeFolders(specs map[string]collectionSpec, customTags []storage.CustomTag, reqs []storage.SavedRequest) map[string][]string {
	out := map[string][]string{}
	add := func(collectionID, folder string) {
		if collectionID != "" && folder != "" && !slices.Contains(out[collectionID], folder) {
			out[collectionID] = append(out[collectionID], folder)
		}
	}
	for id, spec := range specs {
		if spec.ParsedSpec != nil {
			out[id] = slices.Clone(spec.Tags)
		}
	}
	for _, t := range customTags {
		add(t.CollectionID, t.Name)
	}
	for _, r := range reqs {
		add(r.CollectionID, r.Tag)
	}
	return out
}

// computeAllTags matches useSavedRequests.ts's getAllTags:
// [...new Set([...specTags, ...customTagNames, ...requestTagNames])].
func computeAllTags(specTags []string, customTags []storage.CustomTag, reqs []storage.SavedRequest) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(t string) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, t := range specTags {
		add(t)
	}
	for _, t := range customTags {
		if t.CollectionID == "" {
			add(t.Name)
		}
	}
	for _, r := range reqs {
		if r.CollectionID == "" {
			add(r.Tag)
		}
	}
	return out
}

// isEditingText reports whether a textinput is currently focused anywhere
// in the app — used to keep single-character bindings like 'q' from being
// swallowed as a global shortcut while the user is typing.
func (m Model) isEditingText() bool {
	return m.TryIt.HeaderTable.Editing || m.Manual.HeaderTable.Editing ||
		m.TryIt.EditingPath || m.TryIt.ParamEditing || m.TryIt.EditingBody ||
		m.Manual.EditingPath || m.Manual.ParamEditing || m.Manual.EditingBody ||
		m.Manual.ShowSaveDialog || m.Mode == ModeRenameTag || m.Mode == ModeCollectionPrompt || m.CollectionAuth.Form.Active ||
		m.Search.Typing || (m.ShowSchemas && m.Schemas.Filtering) ||
		m.Viewer.Prompt != promptNone || m.Manual.AuthForm.Active || m.Info.Settings.Editing ||
		m.Info.Auth.Editing || m.Info.Auth.Form.Active || m.Info.Environments.InsertingVar || m.Info.Environments.AddingEnv
}

func (m Model) isCustomTag(name string) bool {
	for _, t := range m.CustomTags {
		if t.CollectionID == "" && t.Name == name {
			return true
		}
	}
	return false
}

// WithSource records where the spec was loaded from, enabling Ctrl+R reload.
func (m Model) WithSource(source string) Model {
	m.Source = source
	return m
}

// WithOrigin makes Ctrl+R fetch the spec from origin and update the local
// copy at Source.
func (m Model) WithOrigin(origin string) Model {
	m.Origin = origin
	return m
}

func (m Model) Init() tea.Cmd { return nil }

// responseMsg carries a completed request's result back into Update — the
// tea.Cmd pattern that keeps HTTP execution out of Update itself.
type responseMsg struct {
	response *request.Response
	curl     string
	owner    string // see viewerOwner; "" shows everywhere
	seq      int    // see requestSeq; 0 is always current
	result   *runner.Result
	saveErr  error // from storing the endpoint's override before the run
}

// reloadMsg carries the result of a Ctrl+R reload, matching
// useOpenAPI.ts's reload(): on success the whole spec is swapped in; on
// failure the TS app discards its working UI in favor of a full-screen
// error (App.tsx renders the error branch whenever `error` is set,
// regardless of whether a previous `spec` still exists) — replicated in
// View() via SpecError taking priority over everything else.
type reloadMsg struct {
	spec *openapi.ParsedSpec
	err  error
}

func (m Model) reloadCmd() tea.Cmd {
	source, origin := m.Source, m.Origin
	if origin == "" {
		return func() tea.Msg {
			parsed, err := openapi.ParseOpenAPISpec(source)
			return reloadMsg{spec: parsed, err: err}
		}
	}
	return func() tea.Msg {
		data, err := openapi.Load(origin)
		if err != nil {
			return reloadMsg{err: err}
		}
		parsed, err := openapi.Parse(data, origin)
		if err != nil {
			return reloadMsg{err: err}
		}
		return reloadMsg{spec: parsed, err: storage.SaveSpec(source, data)}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width, m.Height = msg.Width, msg.Height
		return m, nil
	case responseMsg:
		return m.applyResponse(msg)
	case yankExpiredMsg:
		var cmd tea.Cmd
		m.Viewer, cmd = m.Viewer.Update(msg)
		return m, cmd
	case bodyEditedMsg:
		return m.applyEditedBody(msg), nil
	case scriptEditedMsg:
		return m.applyEditedScript(msg), nil
	case curlPastedMsg:
		return m.applyPastedCurl(msg), nil
	case responseSavedMsg:
		m.Notice = "Saved response to " + msg.path
		if msg.err != nil {
			m.Notice = "Could not save response: " + msg.err.Error()
		}
		return m, nil
	case collectionsImportedMsg:
		return m.applyImport(msg), nil
	case variablesEditedMsg:
		return m.applyEditedVariables(msg), nil
	case oauthTokenMsg:
		return m.applyOAuthToken(msg), nil
	case reloadMsg:
		return m.applyReload(msg), nil
	case tea.KeyMsg:
		m.Notice = ""
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) applyReload(msg reloadMsg) Model {
	m.SpecLoading = false
	if msg.err != nil && m.Origin != "" {
		// The local copy still works.
		m.Notice = "Not updated, using the saved copy: " + msg.err.Error()
		return m
	}
	if msg.err != nil {
		m.SpecError = msg.err.Error()
		return m
	}
	m.SpecError = ""
	m.Spec = msg.spec
	m.AllTags = computeAllTags(msg.spec.Tags, m.CustomTags, m.SavedRequests)
	m.EndpointsByTag = openapi.GetEndpointsByTag(msg.spec.Endpoints)
	// Preserve which tags were expanded across the reload, same as TS
	// (usePanelNavigation's expandedTags is untouched by a spec refresh).
	m = m.rebuildFlatList()
	m.LeftIndex = m.safeLeftIndex()
	m.Mode = ModeBrowse
	if m.Loading {
		m = m.cancel()
	}
	m.Viewer = responseViewer{}
	m.RightScroll = 0
	if m.Origin != "" {
		m.Notice = "Updated from " + m.Origin
	}
	return m
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// 'q' always quits, even mid-reload or on the full-screen error view —
	// matches the TS app's onQuit binding staying mounted regardless of
	// what App.tsx is currently rendering. The one exception: while a
	// textinput is focused, 'q' must reach it as a literal character
	// (typing a path/param/body containing the letter 'q') rather than
	// quitting the app out from under the user.
	if key == "q" && !m.isEditingText() {
		m.Quitting = true
		return m, tea.Quit
	}

	// A failed reload replaces the whole UI with an error view in TS
	// (App.tsx: `if (error || !spec) return <ErrorScreen/>`, evaluated
	// before Header/panels/StatusBar render at all) — only retry (Ctrl+R)
	// and quit make sense here.
	if m.SpecError != "" {
		if key == "ctrl+r" {
			m.SpecLoading, m.SpecError = true, ""
			return m, m.reloadCmd()
		}
		return m, nil
	}
	if m.SpecLoading {
		return m, nil
	}

	if m.ShowHelp {
		return m.handleHelpKey(key)
	}
	if m.ShowInfo {
		return m.handleInfoKey(msg)
	}
	if m.ShowSchemas {
		var done bool
		var cmd tea.Cmd
		m.Schemas, done, cmd = m.Schemas.Update(msg, max(m.Height-8, 10))
		m.ShowSchemas = !done
		return m, cmd
	}
	if m.ShowHistory {
		return m.handleHistoryKey(key)
	}
	if m.CollectionAuth.Form.Active {
		return m.handleCollectionAuthKey(msg)
	}
	if m.Search.Typing {
		return m.handleSearchKey(msg)
	}
	if m.Viewer.Prompt != promptNone {
		return m.handleViewerPromptKey(msg)
	}
	if m.DeleteConfirm != nil {
		return m.handleDeleteConfirmKey(key), nil
	}
	if m.Loading && !m.isEditingText() {
		switch key {
		case "esc":
			return m.cancel(), nil
		case "e":
			m.Notice = "A request is already running (Esc: cancel)"
			return m, nil
		}
	}

	// Every other mode has its own Update entry point; browse (the
	// default/fallthrough Mode) has handleBrowseKey in browse.go —
	// everything past this dispatch used to live inline here, unreachable
	// once any of the cases above already returned.
	switch m.Mode {
	case ModeManual:
		return m.handleManualKey(msg)
	case ModeRenameTag:
		return m.handleRenameTagKey(msg)
	case ModeCollectionPrompt:
		return m.handleCollectionPromptKey(msg)
	case ModeTryIt:
		return m.handleTryItKey(msg)
	default:
		return m.handleBrowseKey(msg)
	}
}

// leftPanelWidth is the left panel's outer width; the right panel takes the
// rest of the terminal.
func (m Model) leftPanelWidth() int {
	pct := 30
	if m.LeftExpanded {
		pct = 50
	}
	return max(m.Width*pct/100, 20)
}

// rightPanelLayout replicates View()/renderRightPanel's layout math
// (leftWidth/rightWidth/inner/visibleHeight) — shared by scrollToResponse
// and clampRightScroll below so both compute scroll positions against the
// exact same content width/height the next render will actually use.
// Returns rightWidth too (not just inner): renderTryItLines/
// renderEndpointLines take the already-border-adjusted inner, but
// renderManualLines re-derives its own inner from the outer width, so
// rightPanelLineCount needs both conventions available.
func (m Model) rightPanelLayout() (rightWidth, inner, visibleHeight int) {
	contentHeight := max(m.Height-8, 10)
	rightWidth = max(m.Width-m.leftPanelWidth(), 20)
	return rightWidth, max(rightWidth-4, 1), max(contentHeight-2, 1)
}

// rightPanelLineCount returns how many lines the right panel would render
// right now for clampRightScroll below — deliberately re-derived rather
// than cached, the same content-dependent recompute scrollToResponse
// already does for the same reason (cheap relative to a keypress).
func (m Model) rightPanelLineCount(rightWidth, inner int) int {
	switch m.Mode {
	case ModeTryIt:
		if m.TryIt.Endpoint == nil {
			return 0
		}
		lines, _ := m.renderTryItLines(m.TryIt.Endpoint, inner)
		return len(lines)
	case ModeManual:
		return len(m.renderManualLines(rightWidth))
	}
	item := m.selectedItem()
	if item == nil {
		return 0
	}
	switch item.Type {
	case ItemTag:
		return len(m.renderTagLines(item.group(), inner))
	case ItemEndpoint:
		return len(m.renderEndpointLines(item.Endpoint, m.ActivePanel == PanelRight, inner))
	case ItemSavedRequest:
		return len(m.renderSavedRequestLines(item.SavedRequest, inner))
	case ItemCollection:
		return len(m.renderCollectionLines(item.Collection, inner))
	case ItemMain:
		return len(m.renderMainLines(inner))
	}
	return 0
}

// clampRightScroll bounds RightScroll to the range render will actually
// use. Scroll keys increment/decrement it freely (matching the existing
// "clamp at render time" pattern already in renderRightPanel), but without
// this, repeatedly scrolling past the bottom (or, in try-it-out's
// BODY-focused case, past the top) accumulates a hidden offset that then
// silently eats an equal number of presses in the other direction before
// the view visibly moves — found via a user report ("press down 5
// times... have to press up 5 times up to begin scroll up").
func (m Model) clampRightScroll() int {
	rightWidth, inner, visibleHeight := m.rightPanelLayout()
	total := m.rightPanelLineCount(rightWidth, inner)
	return min(max(m.RightScroll, 0), max(total-visibleHeight, 0))
}

// scrollToResponse computes the right-panel scroll offset that brings the
// just-arrived response into view, replicating renderRightPanel's own
// layout math (leftWidth/rightWidth/inner) so Update can decide the target
// offset without View having any say in state. Deliberate improvement over
// TS, not a port of it: App.tsx just resets scroll to 0 (top of the
// endpoint doc) after executing, which doesn't actually reveal the response
// unless it happens to fit above the fold — found via a user report that a
// fresh response wasn't visible without manually scrolling down every time.
// Falls back to 0 for anything this can't compute a real answer for (no
// endpoint selected).
func (m Model) scrollToResponse() int {
	item := m.selectedItem()
	if m.Mode != ModeManual && (item == nil || item.Type == ItemTag) {
		return 0
	}

	rightWidth, inner, _ := m.rightPanelLayout()

	var lines []string
	switch {
	case m.Mode == ModeManual:
		lines = m.renderManualLines(rightWidth)
	case m.Mode == ModeTryIt:
		lines, _ = m.renderTryItLines(item.Endpoint, inner)
	case item.Type == ItemSavedRequest:
		lines = m.renderSavedRequestLines(item.SavedRequest, inner)
	default:
		lines = m.renderEndpointLines(item.Endpoint, m.ActivePanel == PanelRight, inner)
	}
	responseLines := m.renderResponseBlock(inner)
	if len(responseLines) == 0 {
		return 0
	}
	responseStart := max(len(lines)-len(responseLines), 0)
	// renderResponseBlock always leads with a blank separator line before
	// the actual "RESPONSE ..." heading (visual spacing from whatever's
	// above it) — skip past it so the heading itself lands at the top of
	// the viewport, not one blank row below the top.
	if responseLines[0] == "" {
		responseStart++
	}
	// Deliberately not scrollToShow: that's minimal-motion "nudge just
	// enough to bring one line into view" tracking, meant for following a
	// cursor that moves a row at a time (try-it-out's param rows). Landing
	// the response's first line at the *bottom* edge of the viewport
	// technically satisfies "in view" but shows almost none of it — the
	// user wants the response section itself at the top, like a jump, not
	// a nudge.
	//
	// Also deliberately NOT clamped to max(len(lines)-visibleHeight, 0):
	// that clamp exists so a plain scroll never leaves dangling blank rows
	// at the bottom of the viewport, but applied here it pulls the start
	// backward whenever the response is short (found via a user
	// screenshot: a short response left several lines of the *preceding*
	// section's content bleeding in above "RESPONSE ..." instead of the
	// heading sitting flush under the box's top border). A short response
	// leaving blank rows at the bottom is the right tradeoff — the heading
	// must always be the first visible line. renderRightPanel's own
	// rendering already pads a too-short `visible` slice with blank lines,
	// so this is safe.
	return responseStart
}
