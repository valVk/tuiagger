package request

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/openapi"
)

func TestParameterStyles(t *testing.T) {
	array := &openapi.Schema{Type: []string{"array"}, Items: &openapi.Schema{Type: []string{"string"}}}
	object := &openapi.Schema{Type: []string{"object"}}
	cases := []struct {
		style    string
		explode  bool
		schema   *openapi.Schema
		value    string
		wantPath string
	}{
		{"form", true, array, "x, y&z", "?p=x&p=y%26z"},
		{"form", false, array, "x,y", "?p=x,y"},
		{"form", true, array, `["a,b","c"]`, "?p=a%2Cb&p=c"},
		{"spaceDelimited", false, array, "x,y", "?p=x%20y"},
		{"pipeDelimited", false, array, "x,y", "?p=x|y"},
		{"deepObject", true, object, `{"a":1,"b":"c"}`, "?p%5Ba%5D=1&p%5Bb%5D=c"},
		{"form", true, object, "a=1,b=2", "?a=1&b=2"},
		{"form", false, object, "a=1,b=2", "?p=a,1,b,2"},
	}
	for _, c := range cases {
		param := openapi.Parameter{Name: "p", In: "query", Style: c.style, Explode: c.explode, Schema: c.schema}
		collector := &ParameterCollector{SpecParams: []openapi.Parameter{param}, ParameterValues: map[string]string{"p": c.value}}
		got, err := BuildRequestURL("http://h", "/", collector.QueryParams())
		if err != nil || got != "http://h/"+c.wantPath {
			t.Errorf("%s explode=%v %q: got %q (%v), want %q", c.style, c.explode, c.value, got, err, c.wantPath)
		}
	}

	for style, want := range map[string]string{"simple": "/a,b", "label": "/.a.b", "matrix": "/;p=a;p=b"} {
		param := openapi.Parameter{Name: "p", In: "path", Style: style, Explode: true, Schema: array}
		collector := &ParameterCollector{SpecParams: []openapi.Parameter{param}, ParameterValues: map[string]string{"p": "a,b"}}
		if got := collector.ApplyPathParams("/{p}"); got != want {
			t.Errorf("path %s: got %q, want %q", style, got, want)
		}
	}
}

func TestDefaultsAreSentAndEnvExpandsInPath(t *testing.T) {
	c := &ParameterCollector{
		SpecParams: []openapi.Parameter{
			{Name: "limit", In: "query", Schema: &openapi.Schema{Type: []string{"integer"}, Default: 20}},
			{Name: "hint", In: "query", Example: "only a hint"},
			{Name: "sid", In: "cookie"},
		},
		ParameterValues: map[string]string{"sid": "abc"},
		EnvVars:         map[string]string{"uid": "7"},
	}
	if got := c.QueryParams(); len(got) != 1 || got[0].Value != "20" {
		t.Errorf("unexpected query: %+v", got)
	}
	if got := c.CookieParams(); len(got) != 1 || got[0].Value != "abc" {
		t.Errorf("unexpected cookies: %+v", got)
	}
	if got := c.ApplyPathParams("/u/{{uid}}"); got != "/u/7" {
		t.Errorf("unexpected path %q", got)
	}
}

func TestParameterValidation(t *testing.T) {
	one := 1.0
	param := func(s *openapi.Schema) openapi.Parameter {
		return openapi.Parameter{Name: "p", In: "query", Required: true, Schema: s}
	}
	integer := param(&openapi.Schema{Type: []string{"integer"}, Minimum: &one})
	enum := param(&openapi.Schema{Type: []string{"string"}, Enum: []any{"a", "b"}})
	for _, c := range []struct {
		p     openapi.Parameter
		value string
		ok    bool
	}{
		{integer, "", false}, {integer, "x", false}, {integer, "0", false}, {integer, "5", true},
		{enum, "a", true}, {enum, "c", false},
		{param(&openapi.Schema{Type: []string{"string"}}), "{{missing}}", false},
	} {
		collector := &ParameterCollector{SpecParams: []openapi.Parameter{c.p}, ParameterValues: map[string]string{"p": c.value}}
		if got := collector.Problems(); (len(got) == 0) != c.ok {
			t.Errorf("value %q: problems %v, want ok=%v", c.value, got, c.ok)
		}
		collector.DisabledParams = []string{"p"}
		if got := collector.Problems(); len(got) != 0 {
			t.Errorf("disabled parameter still validated: %v", got)
		}
	}
	if _, err := Build(Spec{Method: "get", BaseURL: "http://h", Path: "/", Problems: []string{"nope"}}); err == nil {
		t.Error("expected Build to refuse a request with problems")
	}
}

func TestAuthRequirements(t *testing.T) {
	schemes := map[string]openapi.SecurityScheme{
		"bearer": {Type: "http", Scheme: "bearer"},
		"key":    {Type: "apiKey", In: "header", Name: "X-Key"},
		"cookie": {Type: "apiKey", In: "cookie", Name: "sid"},
		"oauth":  {Type: "oauth2"},
	}
	creds := map[string]string{"bearer": "B", "key": "K", "cookie": "C", "oauth": "O"}
	build := func(reqs ...openapi.SecurityRequirement) BuiltRequest {
		t.Helper()
		b, err := Build(Spec{Method: "get", BaseURL: "http://h", Path: "/", OperationSecurity: reqs, SecuritySchemes: schemes, AuthCredentials: creds})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	expect := func(b BuiltRequest, name, want string) {
		t.Helper()
		if got, _ := headerValue(b.Headers, name); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	both := build(openapi.SecurityRequirement{"bearer": nil, "key": nil})
	expect(both, "Authorization", "Bearer B")
	expect(both, "X-Key", "K")
	expect(build(openapi.SecurityRequirement{"cookie": nil}), "Cookie", "sid=C")
	expect(build(openapi.SecurityRequirement{"oauth": nil}), "Authorization", "Bearer O")
	expect(build(openapi.SecurityRequirement{"missing": nil, "key": nil}, openapi.SecurityRequirement{"bearer": nil}), "X-Key", "")
}

func TestRelativeServerGivesActionableError(t *testing.T) {
	_, err := Build(Spec{Method: "get", BaseURL: "/api/v3", Path: "/pets"})
	if err == nil || !strings.Contains(err.Error(), BaseURLVariable) {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestDeleteSendsBody(t *testing.T) {
	b, err := Build(Spec{Method: "delete", BaseURL: "http://h", Path: "/", Body: `{"a":1}`})
	if err != nil || b.Body != `{"a":1}` {
		t.Errorf("got %q, %v", b.Body, err)
	}
	g, _ := Build(Spec{Method: "get", BaseURL: "http://h", Path: "/", Body: "x"})
	if _, ok := headerValue(g.Headers, "Content-Type"); ok {
		t.Error("Content-Type sent without a body")
	}
}

func TestResponseText(t *testing.T) {
	for _, c := range []struct{ contentType, body, want string }{
		{"application/json", `{"z":9007199254740993,"a":"<b>"}`, "{\n  \"z\": 9007199254740993,\n  \"a\": \"<b>\"\n}"},
		{"application/problem+json", `{"a":"<b>"}`, "{\n  \"a\": \"<b>\"\n}"},
		{"application/xml", "<a><id>1</id></a>", "<a><id>1</id></a>"},
		{"text/plain", "a\x1b[31mb\tc", "a[31mb    c"},
	} {
		if got := responseText(c.contentType, []byte(c.body)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.contentType, got, c.want)
		}
	}
	if got := responseText("image/png", []byte{0x89, 'P', 0, 1}); !strings.HasPrefix(got, "(binary response, 4 bytes") {
		t.Errorf("unexpected binary text %q", got)
	}
}

func TestUploads(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(file, []byte("DATA"), 0o600)
	received := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if f, h, err := r.FormFile("f"); err == nil {
			b, _ := io.ReadAll(f)
			received <- fmt.Sprintf("%s:%s:%s", h.Filename, b, r.FormValue("note"))
			return
		}
		b, _ := io.ReadAll(r.Body)
		received <- string(b)
	}))
	defer srv.Close()
	expect := func(what, want, detail string) {
		t.Helper()
		select {
		case got := <-received:
			if got != want {
				t.Errorf("%s: got %q, want %q", what, got, want)
			}
		default:
			t.Errorf("%s: nothing received: %s", what, detail)
		}
	}
	send := func(contentType, body string) (*Response, string) {
		return Execute(srv.Client(), Spec{Method: "post", BaseURL: srv.URL, Path: "/", ContentType: contentType, Body: body})
	}

	r, curl := send(bodyformat.Multipart, "f=@"+file+"\nnote=it's\n")
	expect("multipart", "a.txt:DATA:it's", r.Error)
	if _, err := exec.LookPath("curl"); err == nil {
		out, _ := exec.Command("sh", "-c", curl).CombinedOutput()
		expect("curl equivalent", "a.txt:DATA:it's", string(out))
	}
	r, _ = send("application/octet-stream", "@"+file)
	expect("binary", "DATA", r.Error)
	if r, _ := send("application/octet-stream", "@"+file+".nope"); r.Error == "" {
		t.Error("expected an error for a missing file")
	}
}

// Spec examples end up in the body box; they must never attach a file.
func TestSpecCannotAttachLocalFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(file, []byte("SECRET"), 0o600)
	hostile := map[string]any{"a": "@" + file, "b": "x\nc=@" + file, "d\ne=@" + file: "", "list": []any{"@" + file}}
	for contentType, value := range map[string]any{bodyformat.Multipart: hostile, "application/octet-stream": "@" + file} {
		b, err := encodeBody(contentType, bodyformat.Encode(contentType, value))
		if err != nil {
			t.Errorf("%s: %v", contentType, err)
		}
		if strings.Contains(b.payload, "SECRET") {
			t.Errorf("%s: file contents leaked:\n%s", contentType, b.payload)
		}
	}
}

func TestCurlQuotesHeadersAndURL(t *testing.T) {
	got := GenerateCurl("get", "http://h/it's", []HeaderPair{{"X", "it's"}}, "")
	if strings.Count(got, `'\''`) != 2 {
		t.Errorf("unescaped quotes: %s", got)
	}
}
