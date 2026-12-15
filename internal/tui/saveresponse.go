package tui

import (
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/valVK/tuiagger/internal/request"
)

// responseSavedMsg reports where a response body was written.
type responseSavedMsg struct {
	path string
	err  error
}

// saveResponseCmd writes the body exactly as received to a new file in the
// working directory.
func saveResponseCmd(resp *request.Response) tea.Cmd {
	return func() tea.Msg {
		dir, err := os.Getwd()
		if err != nil {
			return responseSavedMsg{err: err}
		}
		path := filepath.Join(dir, "tuiagger-response-"+time.Now().Format("20060102-150405.000")+responseExt(resp.Headers["Content-Type"]))
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return responseSavedMsg{err: err}
		}
		_, err = f.Write(resp.Raw)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		return responseSavedMsg{path: path, err: err}
	}
}

// responseExt names the common types itself; the system's MIME table lists
// surprising first choices such as .htm or .jfif.
func responseExt(contentType string) string {
	mediaType, _, _ := strings.Cut(contentType, ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	known := map[string]string{
		"text/plain": ".txt", "text/html": ".html", "text/csv": ".csv",
		"image/jpeg": ".jpg", "image/png": ".png", "application/pdf": ".pdf", "application/zip": ".zip",
	}
	switch ext := known[mediaType]; {
	case ext != "":
		return ext
	case strings.HasSuffix(mediaType, "json"):
		return ".json"
	case strings.HasSuffix(mediaType, "xml"):
		return ".xml"
	}
	if exts, _ := mime.ExtensionsByType(mediaType); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}
