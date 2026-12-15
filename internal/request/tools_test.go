package request

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/storage"
)

func TestParseCurl(t *testing.T) {
	req, err := ParseCurl(`curl -sSL 'https://api.example.com/v1/items?q=a%20b&x=1' \
  -H 'Accept: application/json' -H "X-Quote: say \"hi\"" \
  -H 'Content-Type: application/json' -u me:secret \
  --data-raw $'{"name":"O\'Brien\u0021"}' --compressed | jq .`)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "POST" || req.Path != "https://api.example.com/v1/items" || req.Body != `{"name":"O'Brien!"}` || req.ContentType != "application/json" {
		t.Errorf("got %+v", req)
	}
	if len(req.QueryParams) != 2 || req.QueryParams[0].Value != "a b" {
		t.Errorf("query %+v", req.QueryParams)
	}
	if len(req.Headers) != 3 || req.Headers[1].Value != `say "hi"` {
		t.Errorf("headers %+v", req.Headers)
	}
	if req.Auth == nil || req.Auth.Type != storage.AuthBasic || req.Auth.Value != "me:secret" {
		t.Errorf("auth %+v", req.Auth)
	}

	for command, want := range map[string][4]string{
		"curl example.com":                             {"GET", "http://example.com", "", ""},
		"curl -XDELETE http://h/1":                     {"DELETE", "http://h/1", "", ""},
		"curl -I http://h":                             {"HEAD", "http://h", "", ""},
		"curl http://h -d a=1 -d b=x%20y":              {"POST", "http://h", "application/x-www-form-urlencoded", "a=1\nb=x y"},
		"curl http://h --data-urlencode 'a=1 & 2'":     {"POST", "http://h", "application/x-www-form-urlencoded", "a=1 & 2"},
		"curl -X PUT http://h -F f=@/tmp/a.png -F n=v": {"PUT", "http://h", bodyformat.Multipart, "f=@/tmp/a.png\nn=v"},
		"curl http://h --form-string n=@v":             {"POST", "http://h", bodyformat.Multipart, `n=\@v`},
		"curl -o out.txt --json '{}' --url=http://h":   {"POST", "http://h", "application/json", "{}"},
		"curl --data-binary @/tmp/x http://h":          {"POST", "http://h", "application/octet-stream", "@/tmp/x"},
		"curl -G http://h -d q=1":                      {"GET", "http://h", "", ""},
	} {
		got, err := ParseCurl(command)
		if err != nil {
			t.Errorf("%s: %v", command, err)
			continue
		}
		if have := [4]string{got.Method, got.Path, got.ContentType, got.Body}; have != want {
			t.Errorf("%s: got %q, want %q", command, have, want)
		}
	}
	for _, bad := range []string{"", "wget http://h", "curl", "curl 'http://h", "curl -H"} {
		if _, err := ParseCurl(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// What the app generates must come back as the same request, also after a
// real shell has parsed it.
func TestCurlRoundTrip(t *testing.T) {
	body := "{\"a\":\"it's \\\"x\\\" $HOME `id` \\\\ \"}"
	command := GenerateCurl("post", "http://h/p?a=1", []HeaderPair{{"Content-Type", "application/json"}}, body)
	got, err := ParseCurl(command)
	if err != nil || got.Body != body || got.Method != "POST" {
		t.Errorf("got %+v, %v", got, err)
	}
	out, err := exec.Command("sh", "-c", strings.Replace(command, "curl ", "printf '%s\\n' ", 1)).Output()
	if err != nil || !strings.Contains(string(out), body+"\n") {
		t.Errorf("sh saw %q, %v", out, err)
	}
}

func TestWindowsCurl(t *testing.T) {
	ps := curlCommand(ShellPowerShell, "post", "http://h/?a=1&b=2", nil, []curlArg{{"-d", `{"n":"it's \"q\""}`}})
	if want := "curl.exe -X 'POST' `\n  'http://h/?a=1&b=2' `\n  -d '{\\\"n\\\":\\\"it''s \\\\\\\"q\\\\\\\"\\\"}'"; ps != want {
		t.Errorf("PowerShell:\n%s\nwant\n%s", ps, want)
	}
	cmd := curlCommand(ShellCmd, "get", "http://h/?a=1&b=%20", nil, []curlArg{{"-d", "a\n\"%PATH%\""}})
	if want := "curl.exe -X ^\"GET^\" ^\n  ^\"http://h/?a=1^&b=^%^20^\" ^\n  -d ^\"a^\n\n\\^\"^%^PATH^%\\^\"^\""; cmd != want {
		t.Errorf("cmd:\n%s\nwant\n%s", cmd, want)
	}
}

func TestInterpolateBodyKeepsVariablesInTheirField(t *testing.T) {
	env := map[string]string{"evil": "@/etc/passwd", "lines": "x\nf=@/etc/passwd", "name": "a.png", "field": "f=@/etc/passwd"}
	got, err := InterpolateBody(bodyformat.Multipart, "a={{evil}}\nb=@/tmp/{{name}}", env)
	if err != nil || got != "a=\\@/etc/passwd\nb=@/tmp/a.png" {
		t.Errorf("got %q, %v", got, err)
	}
	if refs := FileRefs(bodyformat.Multipart, got); !slices.Equal(refs, []string{"/tmp/a.png"}) {
		t.Errorf("refs %v", refs)
	}
	for _, body := range []string{"a={{lines}}", "{{field}}"} {
		if got, err := InterpolateBody(bodyformat.Multipart, body, env); err == nil {
			t.Errorf("%q became %q", body, got)
		}
	}
	if got, _ := InterpolateBody("application/octet-stream", "{{evil}}", env); len(FileRefs("application/octet-stream", got)) > 0 {
		t.Errorf("variable attached a file: %q", got)
	}
}

func TestClientFor(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/", http.StatusFound)
		}
	}))
	defer srv.Close()
	srv.Config.ErrorLog = nil
	status := func(s storage.Settings, path string) (int, error) {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		res, err := ClientFor(s).Do(req)
		if err != nil {
			return 0, err
		}
		res.Body.Close()
		return res.StatusCode, nil
	}
	if _, err := status(storage.Settings{Proxy: "none"}, "/"); err == nil {
		t.Error("an untrusted certificate was accepted by default")
	}
	if code, err := status(storage.Settings{Proxy: "none", InsecureTLS: true}, "/redirect"); code != 200 || err != nil {
		t.Errorf("insecure: %d, %v", code, err)
	}
	if code, err := status(storage.Settings{Proxy: "none", InsecureTLS: true, NoRedirects: true}, "/redirect"); code != 302 || err != nil {
		t.Errorf("no redirects: %d, %v", code, err)
	}
	bad := filepath.Join(t.TempDir(), "ca.pem")
	os.WriteFile(bad, []byte("nope"), 0o600)
	for _, s := range []storage.Settings{{Proxy: "localhost:1"}, {CACert: bad}, {ClientKey: "k"}, {ClientCert: "/missing"}} {
		s.InsecureTLS = true
		if _, err := status(s, "/"); err == nil || !strings.Contains(err.Error(), "settings:") {
			t.Errorf("%+v: invalid settings were ignored: %v", s, err)
		}
	}
}

func TestWithContextCancels(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	resp, _ := Execute(WithContext(ctx, srv.Client()), Spec{Method: "GET", BaseURL: srv.URL, Path: "/"})
	if resp.Error == "" {
		t.Error("expected the request to be cancelled")
	}
}
