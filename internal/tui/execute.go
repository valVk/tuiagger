package tui

import (
	"strings"

	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/storage"
)

// buildRequestSpec assembles a request.Spec from spec/override context —
// baseURL selection, env/auth loading, path/query/header collection via
// collector — shared by try-it-out's executeWithOverride
// (tryit_execute.go) and the manual builder's runRequestCmd
// (manual_execute.go). body is interpolated against the loaded
// environment here; callers needing a body-scaffold fallback (try-it-out)
// or override persistence (also try-it-out) do that themselves before
// calling in, since only one caller needs either.
func buildRequestSpec(servers []openapi.Server, selectedServer int, store *storage.Store, collector *request.ParameterCollector, method, path, body, contentType string, security []openapi.SecurityRequirement, securitySchemes map[string]openapi.SecurityScheme) request.Spec {
	envVars, authCreds := loadEnvAndAuth(store)
	collector.EnvVars = envVars
	for name, credential := range authCreds {
		authCreds[name] = request.Interpolate(credential, envVars)
	}

	// bodyformat.WireEncode runs after {{env}} interpolation, not before —
	// interpolation must see the human-editable text a form-urlencoded
	// body is still in at this point, not an already percent-escaped
	// string (where a literal "{{" would already be "%7B%7B" and never
	// match). It's a no-op for JSON/XML, so every caller runs it
	// unconditionally rather than special-casing one content type here.
	interpolatedBody := bodyformat.WireEncode(contentType, request.Interpolate(body, envVars))

	return request.Spec{
		Method:            method,
		BaseURL:           resolveBaseURL(servers, selectedServer, envVars),
		Path:              collector.ApplyPathParams(path),
		QueryParams:       collector.QueryParams(),
		HeaderParams:      collector.HeaderParams(),
		CookieParams:      collector.CookieParams(),
		Body:              interpolatedBody,
		Problems:          collector.Problems(),
		ContentType:       contentType,
		OperationSecurity: security,
		SecuritySchemes:   securitySchemes,
		AuthCredentials:   authCreds,
	}
}

// resolveBaseURL is the URL requests go to: the selected server with its
// {variables} and {{env}} references filled in. A server without a host of
// its own (a relative URL in a spec loaded from disk, or no servers at all)
// is placed under the environment's baseUrl.
func resolveBaseURL(servers []openapi.Server, selected int, envVars map[string]string) string {
	base := ""
	if len(servers) > 0 {
		if selected < 0 || selected >= len(servers) {
			selected = 0
		}
		base = request.Interpolate(servers[selected].ResolvedURL(envVars), envVars)
	}
	if strings.Contains(base, "://") {
		return base
	}
	if host := request.Interpolate(envVars[request.BaseURLVariable], envVars); host != "" {
		return strings.TrimRight(host, "/") + "/" + strings.TrimLeft(base, "/")
	}
	if len(servers) == 0 {
		return "http://localhost"
	}
	return base
}

// acceptFor picks the Accept header from the content types the operation
// documents for success, preferring JSON.
func acceptFor(op *openapi.Operation) string {
	fallback := "*/*"
	for _, r := range op.Responses {
		types := sortedContentTypes(r.Response.Content)
		if len(types) == 0 {
			continue
		}
		if strings.HasPrefix(r.Status, "2") {
			return types[0]
		}
		if r.Status == "default" {
			fallback = types[0]
		}
	}
	return fallback
}

// loadEnvAndAuth reads the active environment's variables and stored auth
// credentials at execute time — shared by tryit_execute.go and
// manual_execute.go so both request paths get {{envVar}} interpolation and
// auth injection now that Phase 5 wired credential/environment editing
// into the info popup.
func loadEnvAndAuth(store *storage.Store) (envVars, authCreds map[string]string) {
	if store == nil {
		return nil, nil
	}
	envStore := store.LoadEnvironments()
	if envStore.ActiveIndex >= 0 && envStore.ActiveIndex < len(envStore.Environments) {
		envVars = envStore.Environments[envStore.ActiveIndex].Variables
	}
	authCreds = store.LoadAuth().Credentials
	return envVars, authCreds
}
