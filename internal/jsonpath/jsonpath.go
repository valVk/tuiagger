// Package jsonpath reads values out of JSON text with a small subset of
// JSONPath: $.a.b, $["a b"], $.list[0] (negative counts from the end) and
// [*] for every element. Values keep their original text, so number
// precision and key order survive.
package jsonpath

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ErrNotFound is returned when the document has no value at the path.
var ErrNotFound = errors.New("no value at this path")

// step is an object key, an array index, or every element.
type step struct {
	key     string
	index   int
	isIndex bool
	all     bool
}

func parse(path string) ([]step, error) {
	rest := strings.TrimPrefix(strings.TrimSpace(path), "$")
	bad := fmt.Errorf("invalid path %q: expected something like $.items[0].id", path)
	var steps []step
	for rest != "" {
		switch {
		case rest == "." && len(steps) == 0:
			return nil, nil // the whole document
		case rest[0] == '.':
			end := strings.IndexAny(rest[1:], ".[")
			if end < 0 {
				end = len(rest) - 1
			}
			name := rest[1 : end+1]
			rest = rest[end+1:]
			if name == "" && strings.HasPrefix(rest, "[") && len(steps) == 0 {
				continue // ".[0]", as in jq
			}
			if name == "" {
				return nil, bad
			}
			steps = append(steps, step{key: name, all: name == "*"})
		case strings.HasPrefix(rest, `["`):
			decoder := json.NewDecoder(strings.NewReader(rest[1:]))
			var name string
			if decoder.Decode(&name) != nil {
				return nil, bad
			}
			tail, ok := strings.CutPrefix(rest[1+decoder.InputOffset():], "]")
			if !ok {
				return nil, bad
			}
			steps = append(steps, step{key: name})
			rest = tail
		case rest[0] == '[':
			inside, tail, ok := strings.Cut(rest[1:], "]")
			if !ok {
				return nil, bad
			}
			rest = tail
			if inside == "*" || inside == "" {
				steps = append(steps, step{all: true})
				continue
			}
			index, err := strconv.Atoi(inside)
			if err != nil {
				return nil, bad
			}
			steps = append(steps, step{index: index, isIndex: true})
		default:
			return nil, bad
		}
	}
	return steps, nil
}

// Get returns the value at path as JSON text. A path with [*] returns an
// array of the values found.
func Get(document []byte, path string) (json.RawMessage, error) {
	steps, err := parse(path)
	if err != nil {
		return nil, err
	}
	if !json.Valid(document) {
		return nil, errors.New("the response is not JSON")
	}
	return walk(document, steps)
}

func walk(value json.RawMessage, steps []step) (json.RawMessage, error) {
	if len(steps) == 0 {
		return value, nil
	}
	s, rest := steps[0], steps[1:]
	value = bytes.TrimSpace(value)
	isArray := bytes.HasPrefix(value, []byte("["))
	if s.all || s.isIndex {
		var items []json.RawMessage
		if !isArray || json.Unmarshal(value, &items) != nil {
			return nil, ErrNotFound
		}
		if s.all {
			found := []json.RawMessage{}
			for _, item := range items {
				if v, err := walk(item, rest); err == nil {
					found = append(found, v)
				}
			}
			return json.Marshal(found)
		}
		if s.index < 0 {
			s.index += len(items)
		}
		if s.index < 0 || s.index >= len(items) {
			return nil, ErrNotFound
		}
		return walk(items[s.index], rest)
	}
	var object map[string]json.RawMessage
	if isArray || json.Unmarshal(value, &object) != nil {
		return nil, ErrNotFound
	}
	next, ok := object[s.key]
	if !ok {
		return nil, ErrNotFound
	}
	return walk(next, rest)
}

// Text is the value as it would be typed by hand: strings without quotes,
// anything else as compact JSON.
func Text(value json.RawMessage) string {
	var s string
	if json.Unmarshal(value, &s) == nil && !bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
		return s
	}
	var buf bytes.Buffer
	if json.Compact(&buf, value) != nil {
		return string(value)
	}
	return buf.String()
}

var identifierRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// Key appends an object key to path.
func Key(path, name string) string {
	if identifierRe.MatchString(name) {
		return path + "." + name
	}
	quoted, _ := json.Marshal(name)
	return path + "[" + string(quoted) + "]"
}

// AtLine is the path of the value on the given line of JSON indented by
// json.Indent: one key, element or bracket per line. ok is false if the text
// doesn't have that shape.
func AtLine(lines []string, line int) (path string, ok bool) {
	type container struct {
		path  string
		array bool
		next  int
	}
	var stack []container
	current := "$"
	for i, text := range lines {
		if i > line {
			break
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), ",")
		if text == "}" || text == "]" {
			if len(stack) == 0 {
				return "", false
			}
			current = stack[len(stack)-1].path
			stack = stack[:len(stack)-1]
			continue
		}
		if len(stack) > 0 {
			parent := &stack[len(stack)-1]
			if parent.array {
				current = fmt.Sprintf("%s[%d]", parent.path, parent.next)
				parent.next++
			} else {
				decoder := json.NewDecoder(strings.NewReader(text))
				var name string
				if decoder.Decode(&name) != nil {
					return "", false
				}
				text = strings.TrimSpace(strings.TrimPrefix(text[decoder.InputOffset():], ":"))
				current = Key(parent.path, name)
			}
		} else if i > 0 {
			return "", false
		}
		if text == "{" || text == "[" {
			stack = append(stack, container{path: current, array: text == "["})
		}
	}
	return current, line >= 0 && line < len(lines)
}
