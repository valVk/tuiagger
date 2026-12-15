package request

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

// ValueText renders a default or example the way a user would type it into
// a parameter field: arrays comma-separated, objects as JSON.
func ValueText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []any:
		items := make([]string, len(t))
		for i, item := range t {
			items[i] = ValueText(item)
		}
		return strings.Join(items, ",")
	case map[string]any:
		b, _ := json.Marshal(t)
		return string(b)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

func paramType(p openapi.Parameter) string {
	if p.Schema == nil {
		return ""
	}
	for _, t := range p.Schema.Type {
		if t != "null" {
			return t
		}
	}
	return ""
}

// arrayItems splits an array parameter's text: a JSON array, or
// comma-separated values. JSON is the way to include a comma in an item.
func arrayItems(value string) []string {
	var parsed []any
	if strings.HasPrefix(strings.TrimSpace(value), "[") && decodeJSON(value, &parsed) == nil {
		items := make([]string, len(parsed))
		for i, v := range parsed {
			items[i] = ValueText(v)
		}
		return items
	}
	items := strings.Split(value, ",")
	for i := range items {
		items[i] = strings.TrimSpace(items[i])
	}
	return items
}

// decodeJSON keeps numbers as written instead of rounding through float64.
func decodeJSON(text string, v any) error {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	return dec.Decode(v)
}

type field struct{ name, value string }

// objectFields reads an object parameter's text as JSON, or as k=v pairs
// separated by commas.
func objectFields(value string) ([]field, bool) {
	dec := json.NewDecoder(strings.NewReader(value))
	dec.UseNumber()
	if tok, err := dec.Token(); err == nil && tok == json.Delim('{') {
		var out []field
		for dec.More() {
			key, err := dec.Token()
			var v any
			if err != nil || dec.Decode(&v) != nil {
				return nil, false
			}
			out = append(out, field{fmt.Sprint(key), ValueText(v)})
		}
		return out, true
	}
	var out []field
	for _, pair := range strings.Split(value, ",") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, false
		}
		out = append(out, field{strings.TrimSpace(k), strings.TrimSpace(v)})
	}
	return out, true
}

// escapeQuery percent-encodes a query value; allowReserved keeps the
// characters OpenAPI lists as reserved, except those that would end the
// value.
func escapeQuery(s string, allowReserved bool) string {
	out := url.QueryEscape(s)
	if !allowReserved {
		return out
	}
	for _, c := range ":/?[]@!$'()*,;" {
		out = strings.ReplaceAll(out, url.QueryEscape(string(c)), string(c))
	}
	return out
}

func escapeAll(items []string, escape func(string) string) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = escape(item)
	}
	return out
}

// serializeParam turns one parameter's text into the key/value pairs to
// send, following its style and explode.
func serializeParam(p openapi.Parameter, value string) []storage.KeyValuePair {
	isQuery := p.In == "query"
	pair := func(key, v string, encoded bool) storage.KeyValuePair {
		return storage.KeyValuePair{ID: p.Name, Key: key, Value: v, Enabled: true, Encoded: encoded}
	}
	escape := func(s string) string { return s }
	if isQuery {
		escape = func(s string) string { return escapeQuery(s, p.AllowReserved) }
	}
	whole := []storage.KeyValuePair{pair(p.Name, escape(value), isQuery)}
	if p.ContentType != "" {
		return whole
	}

	switch paramType(p) {
	case "array":
		items := arrayItems(value)
		if p.Explode && p.In != "header" {
			out := make([]storage.KeyValuePair, len(items))
			for i, item := range items {
				out[i] = pair(p.Name, escape(item), isQuery)
			}
			return out
		}
		delimiter := ","
		switch p.Style {
		case "spaceDelimited":
			delimiter = "%20"
		case "pipeDelimited":
			delimiter = "|"
		}
		return []storage.KeyValuePair{pair(p.Name, strings.Join(escapeAll(items, escape), delimiter), isQuery)}

	case "object":
		fields, ok := objectFields(value)
		if !ok {
			return whole
		}
		var out []storage.KeyValuePair
		var flat []string
		for _, f := range fields {
			switch {
			case p.Style == "deepObject":
				out = append(out, pair(p.Name+"["+f.name+"]", escape(f.value), isQuery))
			case p.Explode && p.In != "header":
				out = append(out, pair(f.name, escape(f.value), isQuery))
			case p.Explode:
				flat = append(flat, f.name+"="+f.value)
			default:
				flat = append(flat, escape(f.name), escape(f.value))
			}
		}
		if out != nil {
			return out
		}
		return []storage.KeyValuePair{pair(p.Name, strings.Join(flat, ","), isQuery)}
	}
	return whole
}

// serializePathParam encodes a path parameter per its style (simple, label
// or matrix).
func serializePathParam(p openapi.Parameter, value string) string {
	var parts []string
	named := false // parts are already name=value
	switch paramType(p) {
	case "array":
		parts = escapeAll(arrayItems(value), url.PathEscape)
	case "object":
		fields, ok := objectFields(value)
		if !ok {
			parts = []string{url.PathEscape(value)}
			break
		}
		for _, f := range fields {
			if p.Explode {
				named = true
				parts = append(parts, url.PathEscape(f.name)+"="+url.PathEscape(f.value))
			} else {
				parts = append(parts, url.PathEscape(f.name), url.PathEscape(f.value))
			}
		}
	default:
		parts = []string{url.PathEscape(value)}
	}

	switch p.Style {
	case "label":
		delimiter := ","
		if p.Explode {
			delimiter = "."
		}
		return "." + strings.Join(parts, delimiter)
	case "matrix":
		switch {
		case named:
			return ";" + strings.Join(parts, ";")
		case p.Explode:
			return ";" + p.Name + "=" + strings.Join(parts, ";"+p.Name+"=")
		}
		return ";" + p.Name + "=" + strings.Join(parts, ",")
	}
	return strings.Join(parts, ",")
}

// validateParam returns what is wrong with a parameter's value, or "".
func validateParam(p openapi.Parameter, value string) string {
	if value == "" {
		if p.Required {
			return "required value is missing"
		}
		return ""
	}
	if p.Schema == nil || p.ContentType != "" {
		return ""
	}
	if envVarPattern.MatchString(value) {
		return "unresolved variable " + envVarPattern.FindString(value)
	}
	if paramType(p) == "array" {
		items := arrayItems(value)
		if s := p.Schema; s.MinItems != nil && int64(len(items)) < *s.MinItems {
			return fmt.Sprintf("needs at least %d items", *s.MinItems)
		} else if s.MaxItems != nil && int64(len(items)) > *s.MaxItems {
			return fmt.Sprintf("allows at most %d items", *s.MaxItems)
		}
		for _, item := range items {
			if msg := validateScalar(openapi.Flatten(p.Schema.Items), item); msg != "" {
				return msg
			}
		}
		return ""
	}
	return validateScalar(p.Schema, value)
}

func validateScalar(s *openapi.Schema, value string) string {
	if s == nil || len(s.OneOf) > 0 || len(s.AnyOf) > 0 {
		return ""
	}
	if len(s.Enum) > 0 {
		allowed := make([]string, len(s.Enum))
		for i, e := range s.Enum {
			allowed[i] = ValueText(e)
		}
		if !slices.Contains(allowed, value) {
			return fmt.Sprintf("%q is not one of %s", value, strings.Join(allowed, ", "))
		}
	}
	if len(s.Type) != 1 {
		return "" // 3.1 type unions: anything matching one of them is fine
	}
	switch s.Type[0] {
	case "integer":
		if !integerRe.MatchString(value) {
			return fmt.Sprintf("%q is not an integer", value)
		}
		return validateRange(s, value)
	case "number":
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return fmt.Sprintf("%q is not a number", value)
		}
		return validateRange(s, value)
	case "boolean":
		if value != "true" && value != "false" {
			return fmt.Sprintf("%q is not true or false", value)
		}
	case "string":
		n := int64(len([]rune(value)))
		if s.MinLength != nil && n < *s.MinLength {
			return fmt.Sprintf("must be at least %d characters", *s.MinLength)
		}
		if s.MaxLength != nil && n > *s.MaxLength {
			return fmt.Sprintf("must be at most %d characters", *s.MaxLength)
		}
		// Go's regexp lacks some ECMAScript syntax; skip what it can't compile.
		if s.Pattern != "" {
			if re, err := regexp.Compile(s.Pattern); err == nil && !re.MatchString(value) {
				return "does not match pattern " + s.Pattern
			}
		}
	}
	return ""
}

var integerRe = regexp.MustCompile(`^[+-]?\d+$`)

func validateRange(s *openapi.Schema, value string) string {
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return ""
	}
	if s.Minimum != nil && (n < *s.Minimum || (s.ExclusiveMinimum && n == *s.Minimum)) {
		return fmt.Sprintf("is below the minimum %v", *s.Minimum)
	}
	if s.Maximum != nil && (n > *s.Maximum || (s.ExclusiveMaximum && n == *s.Maximum)) {
		return fmt.Sprintf("is above the maximum %v", *s.Maximum)
	}
	return ""
}
