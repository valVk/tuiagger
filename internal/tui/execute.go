package tui

import (
	"cmp"
	"context"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/runner"
)

// start runs req in the background, ignoring the key if another request is
// still running. owner is the list item the response will belong to; before
// is work to do off the UI goroutine first.
func (m Model) start(owner string, req runner.Request, before func() error) (Model, tea.Cmd) {
	if m.Loading {
		return m, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.Loading = true
	m.cancelRequest = cancel
	m.requestSeq++
	seq, client, store := m.requestSeq, m.HTTPClient, m.Store
	global := runner.GlobalOf(m.Spec.Spec, m.collection(""), nil)
	return m, func() tea.Msg {
		defer cancel()
		var saveErr error
		if before != nil {
			saveErr = before()
		}
		req.Collection = store.Collection(req.CollectionID)
		global.Credentials = runner.Credentials(store, "")
		req.Credentials, req.Global = global.Credentials, global
		if req.Collection != nil {
			req.Credentials = runner.Credentials(store, req.CollectionID)
		}
		result := runner.Run(ctx, client, runner.ActiveEnvironment(store), req)
		return responseMsg{response: result.Response, curl: result.Curl, owner: owner, seq: seq, result: &result, saveErr: saveErr}
	}
}

// cancel abandons the running request; its late result is dropped.
func (m Model) cancel() Model {
	if m.cancelRequest != nil {
		m.cancelRequest()
		m.cancelRequest = nil
	}
	m.Loading = false
	m.requestSeq++
	m.Notice = "Request cancelled"
	return m
}

// applyResponse shows a finished request and stores what it produced.
func (m Model) applyResponse(msg responseMsg) (Model, tea.Cmd) {
	if msg.seq != 0 && msg.seq != m.requestSeq {
		return m, nil
	}
	m.Loading = false
	m.cancelRequest = nil
	if msg.result != nil && m.Store != nil {
		err := cmp.Or(msg.saveErr, msg.result.ApplyEnvironment(m.Store), m.Store.AddHistory(msg.result.History))
		if m.ShowInfo {
			m.Info.Environments = m.Info.Environments.reload(m.Store)
		}
		if err != nil {
			m.Notice = "Request done, but: " + err.Error()
		}
	}
	var cmd tea.Cmd
	m.Viewer, cmd = m.Viewer.Update(msg)
	if m.Mode != ModeBrowse && m.isEditingText() {
		return m, cmd // don't take away what is being typed into
	}
	m.RightScroll = m.scrollToResponse()
	m.FreeScroll = (m.Mode == ModeTryIt && !m.TryIt.BodyFocused) || (m.Mode == ModeManual && !m.Manual.BodyFocused)
	return m, cmd
}

// viewerOwner identifies what a response on screen would belong to.
func (m Model) viewerOwner() string {
	if m.Mode == ModeManual {
		return manualOwner
	}
	if item := m.selectedItem(); item != nil {
		return item.ID
	}
	return ""
}

// manualOwner owns the responses of the manual builder's draft.
const manualOwner = "manual"

// viewerShown reports whether the last response belongs to what is selected.
func (m Model) viewerShown() bool {
	return m.Viewer.Response != nil && (m.Viewer.Owner == "" || m.Viewer.Owner == m.viewerOwner())
}

// acceptTypes lists the content types the operation documents for success,
// preferred one first.
func acceptTypes(op *openapi.Operation) []string {
	var fallback []string
	for _, r := range op.Responses {
		types := sortedContentTypes(r.Response.Content)
		if len(types) == 0 {
			continue
		}
		if strings.HasPrefix(r.Status, "2") {
			return types
		}
		if r.Status == "default" {
			fallback = types
		}
	}
	return fallback
}

func endpointKey(ep *openapi.ParsedEndpoint) string { return string(ep.Method) + " " + ep.Path }

// acceptFor is the Accept header for ep: the type picked with 'A', or the
// preferred documented one.
func (m Model) acceptFor(ep *openapi.ParsedEndpoint) string {
	types := acceptTypes(ep.Operation)
	if chosen := m.Accept[endpointItemID(ep)]; slices.Contains(types, chosen) {
		return chosen
	}
	if len(types) == 0 {
		return "*/*"
	}
	return types[0]
}

// cycleAccept picks the next response content type for ep.
func (m Model) cycleAccept(ep *openapi.ParsedEndpoint) Model {
	types := acceptTypes(ep.Operation)
	if len(types) < 2 {
		m.Notice = "Only one response content type is documented"
		return m
	}
	next := types[(slices.Index(types, m.acceptFor(ep))+1)%len(types)]
	m.Accept[endpointItemID(ep)] = next
	m.Notice = "Accept: " + next
	return m
}
