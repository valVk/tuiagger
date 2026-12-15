package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

// manualState holds one manual-request-builder session — either a fresh
// draft ('m') or an in-progress edit of a saved request ('E'), matching
// App.tsx's ManualState. Query/path and header custom params live in one
// Params list (distinguished by .In) but are split into two independent
// views by splitCustomParams, matching TS's own
// nonHeaderParams/headerParams filtering of one customParams array.
//
// Focus follows useManualPanelKeyboard.ts's actual model — confirmed by
// reading it, not assumed — which is the *same* up/down-boundary-crossing
// scheme useRightPanelKeyboard.ts uses for try-it-out (HeadersFocused/
// BodyFocused booleans, no Tab-driven section cycling at all). An earlier
// version of this file used a homegrown Tab-cycling manualFocus enum that
// didn't exist in TS; replaced to match.
type manualState struct {
	Path           string
	Method         string
	Params         []storage.CustomParameter
	Body           string
	EditingRequest *storage.SavedRequest
	// Folder is the one a new request was started in, for the save dialog.
	Folder string

	EditingPath bool
	PathInput   textinput.Model

	// HeaderTable backs the HEADERS table (In=="header" params only) —
	// mirrors tryItState's field exactly, see headertable.go.
	HeaderTable headerTableState

	// ParamCursor/ParamEditing address the PARAMETERS table (In!="header"
	// params) — the *default* focus whenever nothing else claims it, same
	// as try-it-out. Name/value editing widgets live on HeaderTable, shared
	// with HEADERS editing since only one table is ever mid-edit at once.
	ParamCursor  int // 0..len(non-header Params); == len is the "add new" row
	ParamEditing bool
	ParamAddNew  bool   // editing the add-new row rather than an existing one
	NewParamIn   string // in-progress type ("query"/"path") for the PARAMETERS add-new row

	BodyFocused bool
	EditingBody bool
	BodyInput   textarea.Model
	// BodyScrollFloor mirrors tryItState's field of the same name (see
	// its doc comment) — RightScroll's value at the moment BODY was
	// focused, so 'k' can scroll back up through whatever 'j' scrolled
	// past before unfocusing back to PARAMETERS.
	BodyScrollFloor int
	// ContentTypeTab indexes manualContentTypes (contenttype.go) — cycled
	// by 'c' while BODY is focused, same key/shape as
	// tryItState.ContentTypeTab.
	// Unlike try-it-out, the manual builder has no spec/schema to
	// enumerate declared content types from (a hand-built request can be
	// anything), so this is a fixed 3-way toggle instead of a
	// sortedContentTypes(...) lookup.
	ContentTypeTab int

	ShowSaveDialog bool
	SaveDialog     saveDialogState

	// CollectionID is where the request belongs, or "".
	CollectionID string
	// Auth is nil to use the collection's or the spec's security.
	Auth     *storage.RequestAuth
	AuthForm authFormState
	Extras   storage.Extras
}

// request is the draft in the form it is stored and executed.
func (s manualState) request() storage.ManualRequestState {
	out := storage.ManualRequestState{
		Method: s.Method, Path: s.Path, Body: s.Body, ContentType: manualSelectedContentType(s.ContentTypeTab),
		CollectionID: s.CollectionID, Auth: s.Auth, Extras: s.Extras,
	}
	if out.Method == "" {
		out.Method = "GET"
	}
	runner.SetCustomParams(&out, s.Params)
	return out
}

// withRequest replaces the draft's content.
func (s manualState) withRequest(req storage.ManualRequestState) manualState {
	s.Path, s.Method, s.Body = req.Path, req.Method, req.Body
	s.ContentTypeTab = indexOfContentType(req.ContentType)
	s.Params = runner.CustomParams(req)
	s.CollectionID, s.Auth, s.Extras = req.CollectionID, req.Auth, req.Extras
	return s
}

func newManualState() manualState {
	return manualState{
		Method:     "GET",
		NewParamIn: "query",
		PathInput:  textinput.New(),
		HeaderTable: headerTableState{
			NameInput:  newCellInput(),
			ValueInput: newCellInput(),
		},
		BodyInput: newBodyTextarea(),
	}
}

// enterManualNew starts a blank manual request draft — matches
// useAppKeyboard.ts's 'm' handler. It belongs to the selected collection.
func (m Model) enterManualNew() Model {
	state := newManualState()
	if item := m.selectedItem(); item != nil {
		state.CollectionID = item.CollectionID
		state.Folder = item.TagName
	}
	return m.enterManual(state)
}

func (m Model) enterManual(state manualState) Model {
	m.Manual = state
	m.Mode = ModeManual
	m.ActivePanel = PanelRight
	m.Viewer = responseViewer{}
	// Matches enterTryIt: without this, whatever scroll offset was left
	// over from browsing (or a previous manual session) carries into the
	// new draft instead of starting at the top.
	m.RightScroll, m.FreeScroll = 0, false
	return m
}

// enterManualEdit loads an existing saved request into the builder for
// editing — matches useAppKeyboard.ts's 'E' handler.
func (m Model) enterManualEdit(sr *storage.SavedRequest) Model {
	state := newManualState().withRequest(sr.ManualRequestState)
	state.EditingRequest = sr
	return m.enterManual(state)
}

func (m Model) exitManual() Model {
	m.Mode = ModeBrowse
	m.Manual.ShowSaveDialog = false // an open dialog takes "q" as text
	m.Viewer = responseViewer{}
	return m
}

func indexOfMethod(method string) int {
	for i, m := range httpMethods {
		if strings.EqualFold(m, method) {
			return i
		}
	}
	return 0
}
