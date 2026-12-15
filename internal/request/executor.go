package request

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/openapi"
)

// Response mirrors types/request.ts's ResponseState.
type Response struct {
	Status     int
	StatusText string
	// Headers holds repeated headers as one value per line.
	Headers map[string]string
	// Body is printable text; Raw is exactly what the server sent.
	Body           string
	Raw            []byte
	TimeMs         int64
	Error          string
	RequestMethod  string
	RequestURL     string
	RequestHeaders map[string]string
	RequestBody    string
	// CurlFor holds the equivalent curl command for every Shell.
	CurlFor [shellCount]string
}

// Execute builds and sends spec's request, matching useRequest.ts's
// execute — build/network/decode failures are captured into Response.Error
// rather than returned as a Go error, since (like the TS version) the
// caller always wants a Response to render, error or not. Curl is returned
// separately so it's available even when the build itself fails.
func Execute(client HTTPClient, spec Spec) (*Response, string) {
	built, err := Build(spec)
	if err != nil {
		return &Response{Status: 0, StatusText: "Error", Error: err.Error(), RequestMethod: strings.ToUpper(spec.Method)}, ""
	}

	headerMap := make(map[string]string, len(built.Headers))
	for _, h := range built.Headers {
		headerMap[h.Name] = h.Value
	}

	start := time.Now()

	httpReq, err := http.NewRequest(built.Method, built.URL, strings.NewReader(built.Body))
	if err != nil {
		return &Response{
			Status: 0, StatusText: "Error", Error: err.Error(),
			TimeMs:        time.Since(start).Milliseconds(),
			RequestMethod: built.Method, RequestURL: built.URL,
			RequestHeaders: headerMap, RequestBody: built.BodyDisplay, CurlFor: built.CurlFor,
		}, built.Curl
	}
	for _, h := range built.Headers {
		httpReq.Header.Set(h.Name, h.Value)
	}

	res, err := client.Do(httpReq)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return &Response{
			Status: 0, StatusText: "Error", Error: err.Error(), TimeMs: elapsed,
			RequestMethod: built.Method, RequestURL: built.URL,
			RequestHeaders: headerMap, RequestBody: built.BodyDisplay, CurlFor: built.CurlFor,
		}, built.Curl
	}
	defer res.Body.Close()

	responseHeaders := make(map[string]string, len(res.Header))
	for k := range res.Header {
		responseHeaders[k] = Printable(strings.Join(res.Header.Values(k), "\n"))
	}

	bodyBytes, readErr := io.ReadAll(res.Body)
	errText := ""
	if readErr != nil {
		errText = "reading response body: " + readErr.Error()
	}

	return &Response{
		Status:         res.StatusCode,
		StatusText:     http.StatusText(res.StatusCode),
		Headers:        responseHeaders,
		Body:           responseText(res.Header.Get("Content-Type"), bodyBytes),
		Raw:            bodyBytes,
		Error:          errText,
		TimeMs:         elapsed,
		RequestMethod:  built.Method,
		RequestURL:     built.URL,
		RequestHeaders: headerMap,
		RequestBody:    built.BodyDisplay,
		CurlFor:        built.CurlFor,
	}, built.Curl
}

// responseText renders a response body for display. Only HTML is reduced to
// its text; every other format is shown as received, and JSON is merely
// re-indented so number precision and key order survive.
func responseText(contentType string, body []byte) string {
	mediaType, _, _ := strings.Cut(contentType, ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if mediaType != "" && bodyformat.IsJSON(mediaType) {
		var buf bytes.Buffer
		if json.Indent(&buf, body, "", "  ") == nil {
			return Printable(buf.String())
		}
	}
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return fmt.Sprintf("(binary response, %d bytes, press w to save it)", len(body))
	}
	if mediaType == "text/html" || mediaType == "application/xhtml+xml" {
		return Printable(openapi.HTMLToPlainText(string(body)))
	}
	return Printable(string(body))
}

// Printable drops control characters, so a response can't send escape
// sequences to the terminal, and expands tabs, whose width the layout
// couldn't account for.
func Printable(s string) string {
	s = strings.ReplaceAll(s, "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
