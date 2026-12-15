package request

import "strings"

// HeaderPair preserves header insertion order for reproducible curl output
// (a Go map would randomize it), matching curlGenerator.ts's use of
// Object.entries on an insertion-ordered JS object.
type HeaderPair struct {
	Name  string
	Value string
}

// shellQuote wraps s in single quotes for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// GenerateCurl renders a shell curl command, matching curlGenerator.ts.
func GenerateCurl(method, url string, headers []HeaderPair, body string) string {
	var data []string
	if body != "" {
		// -d would treat a leading @ as a file name.
		flag := "-d "
		if strings.HasPrefix(body, "@") {
			flag = "--data-raw "
		}
		data = append(data, flag+shellQuote(body))
	}
	return curlCommand(method, url, headers, data)
}

func curlCommand(method, url string, headers []HeaderPair, data []string) string {
	parts := []string{"curl -X " + shellQuote(strings.ToUpper(method)), "  " + shellQuote(url)}
	for _, h := range headers {
		parts = append(parts, "  -H "+shellQuote(h.Name+": "+h.Value))
	}
	for _, d := range data {
		parts = append(parts, "  "+d)
	}
	return strings.Join(parts, " \\\n")
}
