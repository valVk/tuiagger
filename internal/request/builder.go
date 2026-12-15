package request

import (
	"errors"
	"slices"
	"strings"

	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

// Spec is everything needed to build one HTTP request, matching
// types/request.ts's RequestSpec.
type Spec struct {
	Method       string
	BaseURL      string
	Path         string // path params already substituted
	QueryParams  []storage.KeyValuePair
	HeaderParams []storage.KeyValuePair
	CookieParams []storage.KeyValuePair
	Body         string
	// ContentType is the request body's format, e.g. "application/json",
	// "application/x-www-form-urlencoded", "application/xml" — a free-form
	// string (not an enum) so a caller can widen the set of supported
	// formats without a type change here. Build() falls back to
	// "application/json" when this is empty, preserving prior behavior for
	// any caller that doesn't set it.
	ContentType string
	// Accept defaults to "application/json" when empty.
	Accept string
	// Problems are reasons this request can't be sent, e.g. a missing
	// required parameter. Build fails if there are any.
	Problems          []string
	OperationSecurity []openapi.SecurityRequirement
	SecuritySchemes   map[string]openapi.SecurityScheme
	AuthCredentials   map[string]string
}

// BuiltRequest is a fully assembled, ready-to-send request plus its curl
// equivalent, matching requestBuilder.ts's BuiltRequest.
type BuiltRequest struct {
	URL     string
	Method  string
	Headers []HeaderPair
	Body    string
	// BodyDisplay is Body as readable text; Body may be binary.
	BodyDisplay string
	Curl        string
	// CurlFor holds the curl command for every Shell.
	CurlFor [shellCount]string
}

// Build assembles URL, headers, auth, body and a curl command.
func Build(spec Spec) (BuiltRequest, error) {
	if len(spec.Problems) > 0 {
		return BuiltRequest{}, errors.New(strings.Join(spec.Problems, "\n"))
	}

	var headers []HeaderPair
	find := func(name string) int {
		return slices.IndexFunc(headers, func(h HeaderPair) bool { return strings.EqualFold(h.Name, name) })
	}
	setHeader := func(name, value string) {
		if i := find(name); i >= 0 {
			headers[i].Value = value
			return
		}
		headers = append(headers, HeaderPair{Name: name, Value: value})
	}

	accept := spec.Accept
	if accept == "" {
		accept = "application/json"
	}
	setHeader("Accept", accept)

	auth := collectAuth(spec)
	for _, h := range auth.headers {
		setHeader(h.Name, h.Value)
	}
	for _, h := range spec.HeaderParams {
		if h.Enabled && h.Key != "" {
			setHeader(h.Key, h.Value)
		}
	}

	var cookies []string
	for _, c := range slices.Concat(auth.cookies, spec.CookieParams) {
		if c.Enabled && c.Key != "" {
			cookies = append(cookies, c.Key+"="+c.Value)
		}
	}
	if len(cookies) > 0 {
		if i := find("Cookie"); i >= 0 && headers[i].Value != "" {
			cookies = append([]string{headers[i].Value}, cookies...)
		}
		setHeader("Cookie", strings.Join(cookies, "; "))
	}

	url, err := BuildRequestURL(spec.BaseURL, spec.Path, slices.Concat(spec.QueryParams, auth.query))
	if err != nil {
		return BuiltRequest{}, err
	}

	method := strings.ToUpper(spec.Method)
	var body encodedBody
	if spec.Body != "" && AllowsBody(method) {
		contentType := spec.ContentType
		if contentType == "" {
			contentType = "application/json"
		}
		if body, err = encodeBody(contentType, spec.Body); err != nil {
			return BuiltRequest{}, err
		}
		// A multipart header must carry the generated boundary, so it can't
		// be overridden by hand.
		if contentType == bodyformat.Multipart || find("Content-Type") < 0 {
			setHeader("Content-Type", body.contentType)
		}
	}

	curlHeaders := headers
	if spec.ContentType == bodyformat.Multipart {
		// curl generates its own boundary.
		curlHeaders = slices.DeleteFunc(slices.Clone(headers), func(h HeaderPair) bool { return strings.EqualFold(h.Name, "Content-Type") })
	}
	var curl [shellCount]string
	for shell := range shellCount {
		curl[shell] = curlCommand(shell, method, url, curlHeaders, body.curl)
	}
	return BuiltRequest{
		URL:         url,
		Method:      method,
		Headers:     headers,
		Body:        body.payload,
		BodyDisplay: body.display,
		Curl:        curl[ShellPOSIX],
		CurlFor:     curl,
	}, nil
}
