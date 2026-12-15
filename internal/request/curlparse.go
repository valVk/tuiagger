package request

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/storage"
)

// curlValueOptions are options whose value is skipped. Without them the
// value would be taken for the URL.
var curlValueOptions = map[string]bool{
	"-o": true, "--output": true, "-m": true, "--max-time": true, "--connect-timeout": true,
	"-x": true, "--proxy": true, "--cacert": true, "-E": true, "--cert": true, "--key": true,
	"-w": true, "--write-out": true, "--retry": true, "-c": true, "--cookie-jar": true,
	"--resolve": true, "-r": true, "--range": true, "--max-redirs": true, "--ciphers": true,
	"-D": true, "--dump-header": true, "--interface": true, "--limit-rate": true, "-T": true, "--upload-file": true,
	"--retry-delay": true, "--retry-max-time": true, "-U": true, "--proxy-user": true, "--cert-type": true, "--key-type": true,
}

// ParseCurl turns a curl command line into a request.
func ParseCurl(command string) (storage.ManualRequestState, error) {
	var req storage.ManualRequestState
	words, err := shellWords(command)
	if err != nil {
		return req, err
	}
	if len(words) == 0 || (words[0] != "curl" && words[0] != "curl.exe") {
		return req, errors.New("not a curl command")
	}

	var (
		target, method string
		data, form     []string
		asQuery, head  bool
		isJSON, isFile bool
	)
	header := func(name, value string) {
		req.Headers = append(req.Headers, pair(name, value))
	}
	for i := 1; i < len(words); i++ {
		word := words[i]
		if !strings.HasPrefix(word, "-") || word == "-" {
			target = word
			continue
		}
		name, value, hasValue := word, "", false
		if strings.HasPrefix(word, "--") {
			name, value, hasValue = strings.Cut(word, "=")
		} else if len(word) > 2 {
			if strings.ContainsRune("XHdFubAeomxEwcrDTU", rune(word[1])) {
				name, value, hasValue = word[:2], word[2:], true
			} else { // a cluster such as -sSL; its last letter may take a value
				head = head || strings.Contains(word, "I")
				asQuery = asQuery || strings.Contains(word, "G")
				name = "-" + word[len(word)-1:]
			}
		}
		next := func() string {
			if !hasValue && i+1 < len(words) {
				i++
				value = words[i]
			}
			return value
		}
		switch name {
		case "-X", "--request":
			method = strings.ToUpper(next())
		case "--url":
			target = next()
		case "-H", "--header":
			key, v, ok := strings.Cut(next(), ":")
			if ok && strings.TrimSpace(v) != "" {
				header(strings.TrimSpace(key), strings.TrimSpace(v))
			}
		case "-A", "--user-agent":
			header("User-Agent", next())
		case "-e", "--referer":
			header("Referer", next())
		case "-b", "--cookie":
			header("Cookie", next())
		case "-u", "--user":
			req.Auth = &storage.RequestAuth{Type: storage.AuthBasic, Value: next()}
		case "--oauth2-bearer":
			req.Auth = &storage.RequestAuth{Type: storage.AuthBearer, Value: next()}
		case "--json":
			isJSON = true
			data = append(data, next())
		case "--data-raw":
			data = append(data, next())
		case "-d", "--data", "--data-ascii", "--data-binary":
			v := next()
			if strings.HasPrefix(v, "@") {
				isFile = true
			}
			data = append(data, v)
		case "--data-urlencode":
			key, v, ok := strings.Cut(next(), "=")
			if !ok {
				data = append(data, url.QueryEscape(key))
				break
			}
			if key != "" {
				key += "="
			}
			data = append(data, key+url.QueryEscape(v))
		case "-F", "--form":
			key, v, _ := strings.Cut(next(), "=")
			if strings.HasPrefix(v, "@") { // drop ;type=... and quotes
				v, _, _ = strings.Cut(v, ";")
				v = "@" + strings.Trim(v[1:], `"`)
			}
			form = append(form, key+"="+v)
		case "--form-string":
			key, v, _ := strings.Cut(next(), "=")
			if strings.HasPrefix(v, "@") {
				v = `\` + v
			}
			form = append(form, key+"="+v)
		case "-G", "--get":
			asQuery = true
		case "-I", "--head":
			head = true
		default:
			if curlValueOptions[name] {
				next()
			}
		}
	}
	if target == "" {
		return req, errors.New("the curl command has no URL")
	}
	if !strings.Contains(target, "://") {
		target = "http://" + target
	}

	target, _, _ = strings.Cut(target, "#")
	path, query, _ := strings.Cut(target, "?")
	req.Path = path
	if asQuery {
		query = strings.Trim(query+"&"+strings.Join(data, "&"), "&")
		data = nil
	}
	req.QueryParams = queryPairs(query)

	switch {
	case len(form) > 0:
		req.ContentType, req.Body = bodyformat.Multipart, strings.Join(form, "\n")
	case isFile && len(data) == 1:
		req.ContentType, req.Body = "application/octet-stream", data[0]
	case isFile:
		return req, errors.New("several -d options with files can't be imported")
	case len(data) > 0:
		req.Body = strings.Join(data, "&")
		req.ContentType = dataContentType(req.Headers, req.Body, isJSON)
		if req.ContentType == "application/x-www-form-urlencoded" {
			req.Body = formLines(req.Body)
		}
	}

	switch {
	case method != "":
	case head:
		method = "HEAD"
	case req.Body != "":
		method = "POST"
	default:
		method = "GET"
	}
	req.Method = method
	return req, nil
}

// dataContentType is the format of a -d body: what the Content-Type header
// says, or else a form, as curl sends it, unless it clearly is JSON.
func dataContentType(headers []storage.KeyValuePair, body string, isJSON bool) string {
	for _, h := range headers {
		if strings.EqualFold(h.Key, "Content-Type") {
			mediaType, _, _ := strings.Cut(h.Value, ";")
			switch {
			case strings.EqualFold(strings.TrimSpace(mediaType), "application/x-www-form-urlencoded"):
				return "application/x-www-form-urlencoded"
			case bodyformat.IsXML(mediaType):
				return "application/xml"
			}
			return "application/json" // plain text editing; the header is sent as given
		}
	}
	if isJSON || strings.HasPrefix(strings.TrimSpace(body), "{") || strings.HasPrefix(strings.TrimSpace(body), "[") {
		return "application/json"
	}
	return "application/x-www-form-urlencoded"
}

func pair(key, value string) storage.KeyValuePair {
	return storage.KeyValuePair{ID: uuid.NewString(), Key: key, Value: value, Enabled: true}
}

func queryPairs(query string) []storage.KeyValuePair {
	var out []storage.KeyValuePair
	for part := range strings.SplitSeq(query, "&") {
		if part != "" {
			key, value, _ := strings.Cut(part, "=")
			out = append(out, pair(unescape(key), unescape(value)))
		}
	}
	return out
}

// formLines shows a urlencoded body as one editable key=value line per
// field.
func formLines(body string) string {
	var lines []string
	for part := range strings.SplitSeq(body, "&") {
		key, value, _ := strings.Cut(part, "=")
		lines = append(lines, unescape(key)+"="+unescape(value))
	}
	return strings.Join(lines, "\n")
}

func unescape(s string) string {
	if decoded, err := url.QueryUnescape(s); err == nil {
		return decoded
	}
	return s
}

// shellWords splits a POSIX command line. Only the first command of a
// pipeline is read; variables and substitutions stay as text.
func shellWords(s string) ([]string, error) {
	var words []string
	var word strings.Builder
	inWord := false
	flush := func() {
		if inWord {
			words = append(words, word.String())
		}
		word.Reset()
		inWord = false
	}
	r := []rune(strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")))
	for i := 0; i < len(r); i++ {
		c := r[i]
		switch {
		case c == ' ' || c == '\t':
			flush()
		case c == '\n' || c == ';' || c == '|' || c == '&' || c == '>':
			flush()
			return words, nil
		case c == '\\':
			i++
			if i < len(r) && r[i] != '\n' {
				word.WriteRune(r[i])
				inWord = true
			}
		case c == '\'' || c == '"' || (c == '$' && i+1 < len(r) && r[i+1] == '\''):
			inWord = true
			ansiC := c == '$'
			if ansiC {
				i++
			}
			quote := r[i]
			closed := false
			for i++; i < len(r); i++ {
				if r[i] == quote {
					closed = true
					break
				}
				if r[i] == '\\' && i+1 < len(r) {
					switch {
					case ansiC:
						n, text := ansiEscape(r[i+1:])
						word.WriteString(text)
						i += n
						continue
					case quote == '"' && strings.ContainsRune("\"\\$`\n", r[i+1]):
						i++
						if r[i] != '\n' {
							word.WriteRune(r[i])
						}
						continue
					}
				}
				word.WriteRune(r[i])
			}
			if !closed {
				return nil, fmt.Errorf("unclosed %c quote in the curl command", quote)
			}
		default:
			word.WriteRune(c)
			inWord = true
		}
	}
	flush()
	return words, nil
}

// ansiEscape decodes one $'...' escape after its backslash, reporting how
// many runes it took.
func ansiEscape(r []rune) (int, string) {
	simple := map[rune]string{'n': "\n", 't': "\t", 'r': "\r", '\\': `\`, '\'': "'", '"': `"`}
	if text, ok := simple[r[0]]; ok {
		return 1, text
	}
	if digits := map[rune]int{'u': 4, 'U': 8, 'x': 2}[r[0]]; digits > 0 {
		n, code := 1, rune(0)
		for n <= digits && n < len(r) {
			d := strings.IndexRune("0123456789abcdef", []rune(strings.ToLower(string(r[n])))[0])
			if d < 0 {
				break
			}
			code = code*16 + rune(d)
			n++
		}
		return n, string(code)
	}
	return 1, `\` + string(r[0])
}
