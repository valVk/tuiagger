package jsonpath

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const doc = `{"a":{"b c":[1,{"id":12345678901234567890}]},"s":"x{","n":null,"e":[],"list":[{"id":"p"},{"id":"q"},{"z":1}]}`

func TestGet(t *testing.T) {
	for path, want := range map[string]string{
		"$.s":               `x{`,
		".a[\"b c\"][1].id": "12345678901234567890",
		"$.list[-2].id":     "q",
		"$.list[*].id":      `["p","q"]`,
		"$.n":               "null",
		"$.a[\"b c\"][0]":   "1",
		"$.e":               "[]",
		"$.list[0]":         `{"id":"p"}`,
		"$":                 doc,
		".":                 doc,
	} {
		got, err := Get([]byte(doc), path)
		if err != nil || Text(got) != want {
			t.Errorf("%s: got %s, %v; want %s", path, Text(got), err, want)
		}
	}
	for _, path := range []string{"$.missing", "$.list[9]", "$.list[-9]", "$.s.x", "$.list.id", "$.a[0]", "x", "$..a", "$[", "$[\"a", "$.a.", "$[x]"} {
		if got, err := Get([]byte(doc), path); err == nil {
			t.Errorf("%s: expected an error, got %s", path, got)
		}
	}
	if _, err := Get([]byte("<html>"), "$"); err == nil {
		t.Error("expected an error for non-JSON")
	}
	if got, err := Get([]byte("[5,6]"), ".[1]"); err != nil || string(got) != "6" {
		t.Errorf("got %s, %v", got, err)
	}
}

// Every line's path must lead back to the value shown on that line.
func TestAtLineRoundTrips(t *testing.T) {
	var buf bytes.Buffer
	json.Indent(&buf, []byte(doc), "", "  ")
	lines := strings.Split(buf.String(), "\n")
	for i, line := range lines {
		path, ok := AtLine(lines, i)
		if !ok {
			t.Fatalf("no path for line %q", line)
		}
		value, err := Get([]byte(doc), path)
		if err != nil {
			t.Fatalf("line %q: %s: %v", line, path, err)
		}
		text := strings.TrimSuffix(strings.TrimSpace(line), ",")
		if last := text[len(text)-1]; strings.HasSuffix(text, ": {") || strings.HasSuffix(text, ": [") || len(text) == 1 && strings.ContainsRune("{}[]", rune(last)) {
			continue
		}
		if !strings.HasSuffix(text, string(value)) {
			t.Errorf("line %q: %s leads to %s", line, path, value)
		}
	}
	if _, ok := AtLine([]string{"plain", "text"}, 1); ok {
		t.Error("text that isn't JSON has no paths")
	}
}
