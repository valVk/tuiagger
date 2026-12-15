package request

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"

	"github.com/valVK/tuiagger/internal/bodyformat"
)

// AllowsBody reports whether a request body is sent for method.
func AllowsBody(method string) bool {
	switch strings.ToUpper(method) {
	case "GET", "HEAD", "TRACE":
		return false
	}
	return true
}

// encodedBody is a request body ready for the wire.
type encodedBody struct {
	payload     string
	contentType string
	// display is what the request tab shows; payload may be binary.
	display string
	// curl holds the equivalent curl data arguments.
	curl []string
}

// encodeBody turns the editable body text into wire bytes. multipart bodies
// are written as "name=value" lines and binary ones as a single "@path";
// everything else is sent as typed.
func encodeBody(contentType, text string) (encodedBody, error) {
	switch {
	case contentType == bodyformat.Multipart:
		return encodeMultipart(text)
	case bodyformat.IsBinary(contentType):
		path, isFile := filePath(strings.TrimSpace(text))
		if !isFile {
			text = strings.TrimPrefix(text, `\`)
			break
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return encodedBody{}, fmt.Errorf("request body: %w", err)
		}
		return encodedBody{
			payload: string(data), contentType: contentType,
			display: fmt.Sprintf("@%s (%d bytes)", path, len(data)),
			curl:    []string{"--data-binary " + shellQuote("@"+path)},
		}, nil
	}
	out := encodedBody{payload: text, contentType: contentType, display: text}
	flag := "-d "
	if strings.HasPrefix(text, "@") {
		flag = "--data-raw "
	}
	out.curl = []string{flag + shellQuote(text)}
	return out, nil
}

// filePath interprets "@path", expanding a leading ~/.
func filePath(value string) (string, bool) {
	path, ok := strings.CutPrefix(value, "@")
	if !ok {
		return "", false
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, rest)
		}
	}
	return path, true
}

func encodeMultipart(text string) (encodedBody, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	var curl []string
	for line := range strings.SplitSeq(text, "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		path, isFile := filePath(value)
		if !isFile {
			value = strings.TrimPrefix(value, `\`)
			if err := w.WriteField(name, value); err != nil {
				return encodedBody{}, err
			}
			curl = append(curl, "--form-string "+shellQuote(name+"="+value))
			continue
		}
		if err := writeFilePart(w, name, path); err != nil {
			return encodedBody{}, fmt.Errorf("field %s: %w", name, err)
		}
		curl = append(curl, "-F "+shellQuote(name+"=@"+path))
	}
	if err := w.Close(); err != nil {
		return encodedBody{}, err
	}
	return encodedBody{payload: buf.String(), contentType: w.FormDataContentType(), display: text, curl: curl}, nil
}

func mimeType(path string) string {
	if t := mime.TypeByExtension(filepath.Ext(path)); t != "" {
		return t
	}
	return "application/octet-stream"
}

func writeFilePart(w *multipart.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "")
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, quote.Replace(name), quote.Replace(filepath.Base(path))))
	h.Set("Content-Type", mimeType(path))
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, f)
	return err
}
