package request

import (
	"encoding/base64"
	"maps"
	"slices"
	"strings"

	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

// authParts is what the chosen security requirement adds to a request.
type authParts struct {
	headers []HeaderPair
	cookies []storage.KeyValuePair
	query   []storage.KeyValuePair
}

// ChosenSchemes names the security schemes whose credentials a request gets,
// sorted. Requirements are alternatives; the schemes inside one are needed together.
// The first fully satisfied requirement wins. If none is, the first one with
// any credential is applied as far as possible, so the server's answer shows
// what's missing.
func ChosenSchemes(spec Spec) []string {
	hasCredential := func(name string) bool {
		_, known := spec.SecuritySchemes[name]
		return known && spec.AuthCredentials[name] != ""
	}
	var chosen, partial openapi.SecurityRequirement
	for _, requirement := range spec.OperationSecurity {
		satisfied := 0
		for name := range requirement {
			// The TLS layer handles mutualTLS; nothing to add here.
			if hasCredential(name) || spec.SecuritySchemes[name].Type == "mutualTLS" {
				satisfied++
			}
		}
		if len(requirement) > 0 && satisfied == len(requirement) {
			chosen = requirement
			break
		}
		if partial == nil && satisfied > 0 {
			partial = requirement
		}
	}
	if chosen == nil {
		chosen = partial
	}

	return slices.DeleteFunc(slices.Sorted(maps.Keys(chosen)), func(name string) bool { return !hasCredential(name) })
}

// collectAuth applies the credentials of the chosen schemes.
func collectAuth(spec Spec) authParts {
	var out authParts
	for _, name := range ChosenSchemes(spec) {
		out.apply(spec.SecuritySchemes[name], spec.AuthCredentials[name])
	}
	return out
}

func (a *authParts) apply(scheme openapi.SecurityScheme, credential string) {
	authorization := func(kind, value string) {
		a.headers = append(a.headers, HeaderPair{Name: "Authorization", Value: kind + " " + value})
	}
	pair := storage.KeyValuePair{ID: scheme.Name, Key: scheme.Name, Value: credential, Enabled: true}
	switch scheme.Type {
	case "http":
		switch strings.ToLower(scheme.Scheme) {
		case "basic":
			authorization("Basic", base64.StdEncoding.EncodeToString([]byte(credential)))
		case "bearer", "":
			authorization("Bearer", credential)
		default:
			authorization(scheme.Scheme, credential)
		}
	case "oauth2", "openIdConnect":
		authorization("Bearer", credential)
	case "apiKey":
		if scheme.Name == "" {
			return
		}
		switch scheme.In {
		case "header":
			a.headers = append(a.headers, HeaderPair{Name: scheme.Name, Value: credential})
		case "query":
			a.query = append(a.query, pair)
		case "cookie":
			a.cookies = append(a.cookies, pair)
		}
	}
}
