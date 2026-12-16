package tui

import (
	"maps"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

// execute saves the current overrides and runs the request in the
// background, matching App.tsx's executeCurrentEndpoint — including the
// in-progress (possibly hand-edited) body, scaffolded once on entering
// try-it-out (see enterTryIt) rather than regenerated on every execute.
//
// Shared by try-it-out's 'e' (uses the in-progress edit state) and browse
// mode's quick-execute 'e' (uses whatever was last saved to disk) — see
// quickExecute.
func (m Model) execute(ep *openapi.ParsedEndpoint) (Model, tea.Cmd) {
	return m.executeWithOverride(ep, m.TryIt.override())
}

// quickExecute runs a request from browse mode using the endpoint's
// saved override (if any), without entering try-it-out — matches
// CLAUDE.md's "e - Quick execute (reuses saved overrides)".
func (m Model) quickExecute(ep *openapi.ParsedEndpoint) (Model, tea.Cmd) {
	var override storage.EndpointOverride
	if m.Store != nil {
		if saved := m.Store.GetEndpointOverride(string(ep.Method), overridePath(ep)); saved != nil {
			override = *saved
		}
	}
	return m.executeWithOverride(ep, override)
}

func (m Model) executeWithOverride(ep *openapi.ParsedEndpoint, override storage.EndpointOverride) (Model, tea.Cmd) {
	// The edit state stays mutable while the request runs.
	override.Params = maps.Clone(override.Params)

	spec, owner := m.specOf(ep.CollectionID)
	req := runner.Request{
		Name:         endpointKey(ep),
		Method:       string(ep.Method),
		Path:         ep.Path,
		SpecParams:   ep.Operation.Parameters,
		ParamValues:  override.Params,
		Disabled:     override.DisabledParams,
		CustomParams: override.CustomParams,
		Body:         override.Body,
		ContentType:  override.ContentType,
		Accept:       m.acceptFor(ep),
		CollectionID: ep.CollectionID,
		Public:       isPublic(ep.Operation),
		Security:     spec.Spec.EffectiveSecurity(ep.Operation.Security),
		Extras:       override.Extras,
	}
	if override.OverridePath != "" {
		req.Path = override.OverridePath
	}
	if override.OverrideMethod != "" {
		req.Method = override.OverrideMethod
	}
	req.Servers, req.Server = runner.Servers(spec.Spec, owner)
	if hasOwnServer(ep, owner) {
		req.Servers, req.Server = ep.Operation.Servers, 0
	}
	if spec.Spec.Components != nil {
		req.Schemes = spec.Spec.Components.SecuritySchemes
	}
	// The override keeps "" for the default content type, see
	// rawContentType.
	if req.ContentType == "" {
		req.ContentType = selectedContentType(ep, 0)
	}
	// Fallback for callers that never went through enterTryIt (browse
	// mode's quick-execute 'e' on an endpoint with no saved override
	// yet) — same realistic-data scaffold, just generated here instead
	// of once up front.
	if body := ep.Operation.RequestBody; req.Body == "" && body != nil && request.AllowsBody(req.Method) {
		req.Body = scaffoldFor(body.Content, req.ContentType, true)
	}

	store := m.Store
	return m.start(endpointItemID(ep), req, func() error { return saveOverride(store, ep, override) })
}

// hasOwnServer reports whether an operation goes to a server of its own in
// the spec. One the user added and selected is meant for all operations.
func hasOwnServer(ep *openapi.ParsedEndpoint, owner *storage.Collection) bool {
	return len(ep.Operation.Servers) > 0 && (owner == nil || owner.CustomServer == "")
}

// isPublic reports whether the spec says an operation needs no credentials,
// rather than saying nothing about it.
func isPublic(op *openapi.Operation) bool { return op.Security != nil && len(op.Security) == 0 }

// saveOverride stores an endpoint's override, or removes it when nothing is
// left in it: an endpoint is marked as "*saved params" only if the user
// changed something.
func saveOverride(store *storage.Store, ep *openapi.ParsedEndpoint, override storage.EndpointOverride) error {
	if store == nil {
		return nil
	}
	return store.UpdateEndpointOverride(string(ep.Method), overridePath(ep), func(o *storage.EndpointOverride) bool {
		*o = override
		return !isEmptyOverride(override)
	})
}
