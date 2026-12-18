package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

// siteSpec is the Petstore test spec with an absolute server URL, as it is
// when loaded from the web.
func siteSpec(t *testing.T) *openapi.ParsedSpec {
	t.Helper()
	data, err := os.ReadFile("../openapi/testdata/petstore.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "petstore.json")
	text := strings.Replace(string(data), `{"url":"/api/v3"}`, `{"url":"https://petstore3.swagger.io/api/v3"}`, 1)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := openapi.ParseOpenAPISpec(path)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

// siteClient answers every request of the demo without a network.
type siteClient func(*http.Request) (*http.Response, error)

func (f siteClient) Do(r *http.Request) (*http.Response, error) { return f(r) }

// siteFrame is one screen of the demo on the project site: the key that led
// to it, a caption, and the screen as the terminal shows it (with colors).
type siteFrame struct {
	Key     string `json:"key"`
	Caption string `json:"caption"`
	Screen  string `json:"screen"`
}

// TestSiteFrames renders the demo shown on the project site. It runs only
// when TUIAGGER_SITE_FRAMES names the JSON file to write:
//
//	task site:frames
func TestSiteFrames(t *testing.T) {
	out := os.Getenv("TUIAGGER_SITE_FRAMES")
	if out == "" {
		t.Skip("TUIAGGER_SITE_FRAMES not set")
	}
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})

	client := siteClient(func(r *http.Request) (*http.Response, error) {
		body := `[{"id":10,"name":"doggie","category":{"id":1,"name":"Dogs"},"photoUrls":["https://img.example/doggie.png"],"tags":[{"id":1,"name":"friendly"}],"status":"available"},{"id":11,"name":"whiskers","category":{"id":2,"name":"Cats"},"photoUrls":[],"tags":[],"status":"available"}]`
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})
	store, err := storage.NewStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New(siteSpec(t), "").WithServices(client, store)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m = next.(Model)

	var frames []siteFrame
	add := func(k, caption string, keys ...string) {
		for _, s := range keys {
			m = press(m, key(s))
		}
		frames = append(frames, siteFrame{Key: k, Caption: caption, Screen: m.View()})
	}
	add("", "Open a spec: tags on the left, details on the right")
	add("Enter", "Expand a tag", "enter")
	add("j", "Move through the endpoints", "j", "j", "j")
	add("t", "Try it out: fill in parameters", "t")
	add("e", "Execute: status, headers, body and curl", "e")
	add("v", "Select lines; y copies them", "J", "J", "v", "J", "J", "J")
	add("Esc", "Back to the list, the response stays", "esc", "esc", "esc", "h")
	add("/", "Find an endpoint", "/", "o", "r", "d", "e", "r")
	add(",", "Info panel: servers, auth, environments", "esc", ",")
	add("?", "Every key, one press away", ",", "?")

	data, err := json.MarshalIndent(frames, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
