package request

import (
	"regexp"
	"strings"
)

// HeaderPair preserves header insertion order for reproducible curl output
// (a Go map would randomize it), matching curlGenerator.ts's use of
// Object.entries on an insertion-ordered JS object.
type HeaderPair struct {
	Name  string
	Value string
}

// Shell is a command line a curl command can be written for.
type Shell int

const (
	ShellPOSIX Shell = iota
	ShellPowerShell
	ShellCmd
	shellCount
)

func (s Shell) String() string {
	return [...]string{"sh", "PowerShell", "cmd"}[s]
}

// Next cycles through the shells.
func (s Shell) Next() Shell { return (s + 1) % shellCount }

func (s Shell) quote(text string) string {
	switch s {
	case ShellPowerShell:
		return "'" + strings.ReplaceAll(windowsArg(text), "'", "''") + "'"
	case ShellCmd:
		return cmdQuote(text)
	}
	return shellQuote(text)
}

// shellQuote wraps s in single quotes for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var backslashesBeforeQuote = regexp.MustCompile(`(\\*)"`)

// windowsArg escapes double quotes the way Windows programs parse their
// command line. PowerShell needs it too: up to version 7.2 it passes
// embedded quotes to programs unescaped.
func windowsArg(s string) string {
	s = backslashesBeforeQuote.ReplaceAllString(s, `$1$1\"`)
	// Backslashes at the end would escape the closing quote.
	trimmed := strings.TrimRight(s, `\`)
	return s + s[len(trimmed):]
}

var (
	cmdSpecial = regexp.MustCompile(`[^a-zA-Z0-9\s_\-:=+~'/.,?;()*\x60\\\x{80}-\x{10FFFF}]`)
	cmdPercent = regexp.MustCompile(`%([a-zA-Z0-9_])`)
)

// cmdQuote writes the quotes as ^" so that cmd.exe stays outside its own
// quoting, where ^ escapes every special character.
func cmdQuote(s string) string {
	s = cmdSpecial.ReplaceAllString(windowsArg(strings.ReplaceAll(s, "\r\n", "\n")), "^$0")
	s = cmdPercent.ReplaceAllString(s, "%^$1")
	return `^"` + strings.ReplaceAll(s, "\n", "^\n\n") + `^"`
}

// curlArg is one curl option with its value.
type curlArg struct{ flag, value string }

// GenerateCurl renders a shell curl command, matching curlGenerator.ts.
func GenerateCurl(method, url string, headers []HeaderPair, body string) string {
	var data []curlArg
	if body != "" {
		data = append(data, curlData(body))
	}
	return curlCommand(ShellPOSIX, method, url, headers, data)
}

// curlData passes text as the body. -d would treat a leading @ as a file
// name.
func curlData(text string) curlArg {
	if strings.HasPrefix(text, "@") {
		return curlArg{"--data-raw", text}
	}
	return curlArg{"-d", text}
}

func curlCommand(shell Shell, method, url string, headers []HeaderPair, data []curlArg) string {
	program, continuation := "curl", " \\\n"
	switch shell {
	case ShellPowerShell:
		// Plain "curl" is an alias of Invoke-WebRequest.
		program, continuation = "curl.exe", " `\n"
	case ShellCmd:
		program, continuation = "curl.exe", " ^\n"
	}
	parts := []string{program + " -X " + shell.quote(strings.ToUpper(method)), "  " + shell.quote(url)}
	for _, h := range headers {
		parts = append(parts, "  -H "+shell.quote(h.Name+": "+h.Value))
	}
	for _, d := range data {
		parts = append(parts, "  "+d.flag+" "+shell.quote(d.value))
	}
	return strings.Join(parts, continuation)
}
