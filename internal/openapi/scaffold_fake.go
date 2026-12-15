package openapi

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/brianvoe/gofakeit/v6"
)

// FilePlaceholder is scaffolded for file contents: request bodies read a
// file when a value has the form "@path".
const FilePlaceholder = "@path/to/file"

// Scaffolding limits, for schemas that are recursive or fan out widely.
const (
	maxScaffoldDepth = 8
	maxScaffoldNodes = 2000
)

// ScaffoldFakeBody builds a realistic-looking request body from a schema
// using randomly generated data, honoring the schema's examples, defaults
// and bounds. This is distinct from ScaffoldPlaceholder, which produces
// human-readable placeholders like "<string>".
func ScaffoldFakeBody(s *Schema) any { return (&scaffolder{fake: true}).value(s, 0) }

// ScaffoldPlaceholder builds a representative placeholder value from a
// schema, shown while the real body is still empty.
func ScaffoldPlaceholder(s *Schema) any { return (&scaffolder{}).value(s, 0) }

type scaffolder struct {
	fake  bool
	nodes int
	// ancestors are the schemas being expanded, to cut recursion.
	ancestors []*Schema
}

func (sc *scaffolder) value(s *Schema, depth int) any {
	sc.nodes++
	if s == nil || depth > maxScaffoldDepth || sc.nodes > maxScaffoldNodes {
		return nil
	}
	s = s.resolve()
	if sc.recursing(s) {
		return nil
	}
	sc.ancestors = append(sc.ancestors, s)
	defer func() { sc.ancestors = sc.ancestors[:len(sc.ancestors)-1] }()
	s = Flatten(s)

	if isBinary(s) {
		return FilePlaceholder
	}
	if s.Const != nil {
		return s.Const
	}
	if sc.fake && s.Example != nil {
		return s.Example
	}
	if sc.fake && s.Default != nil {
		return s.Default
	}
	if len(s.Enum) > 0 {
		if sc.fake {
			return s.Enum[gofakeit.Number(0, len(s.Enum)-1)]
		}
		return strings.Join(enumStrings(s.Enum), " | ")
	}

	for _, variant := range s.variants() {
		if sc.recursing(variant.resolve()) {
			continue
		}
		v := sc.value(variant, depth)
		obj, isObj := v.(map[string]any)
		if len(s.Properties) == 0 || !isObj {
			return v
		}
		// Properties declared next to oneOf/anyOf apply to every variant.
		for name, value := range sc.object(s, depth) {
			if _, exists := obj[name]; !exists {
				obj[name] = value
			}
		}
		return obj
	}

	switch primary := s.primaryType(); primary {
	case "object":
		return sc.object(s, depth)
	case "array":
		if s.Items == nil || sc.recursing(s.Items.resolve()) {
			return []any{}
		}
		item := sc.value(s.Items, depth+1)
		items := []any{item}
		if sc.fake && s.MinItems != nil {
			for int64(len(items)) < min(*s.MinItems, 20) {
				items = append(items, sc.value(s.Items, depth+1))
			}
		}
		return items
	default:
		if sc.fake {
			return fakeScalar(s, primary)
		}
		return placeholderScalar(s, primary)
	}
}

func (sc *scaffolder) recursing(s *Schema) bool {
	for _, a := range sc.ancestors {
		if a == s {
			return true
		}
	}
	return false
}

// object skips read-only properties (the server sets those) and optional
// ones whose schema is already being expanded.
func (sc *scaffolder) object(s *Schema, depth int) map[string]any {
	result := make(map[string]any, len(s.Properties))
	for _, prop := range s.Properties {
		if prop.Schema == nil {
			result[prop.Name] = nil
			continue
		}
		target := prop.Schema.resolve()
		if sc.recursing(target) || Flatten(target).ReadOnly {
			continue
		}
		result[prop.Name] = sc.value(prop.Schema, depth+1)
	}
	if len(s.Properties) == 0 && s.AdditionalProperties != nil {
		if v := sc.value(s.AdditionalProperties, depth+1); v != nil {
			result["key"] = v
		}
	}
	return result
}

func placeholderScalar(s *Schema, primary string) any {
	switch primary {
	case "string":
		if s.Format != "" {
			return "<" + s.Format + ">"
		}
		return "<string>"
	case "integer", "number":
		return 0
	case "boolean":
		return false
	}
	return nil
}

func fakeScalar(s *Schema, primary string) any {
	switch primary {
	case "string":
		return fitLength(scaffoldFakeString(s.Format), s)
	case "integer":
		lo, hi := numberBounds(s, 0, 1000, 1)
		return gofakeit.Number(int(lo), int(hi))
	case "number":
		if s.Minimum == nil && s.Maximum == nil {
			if s.Format == "float" {
				return round(float64(gofakeit.Float32()), 2)
			}
			return round(gofakeit.Float64(), 4)
		}
		lo, hi := numberBounds(s, 0, 1000, 0.01)
		return min(max(round(gofakeit.Float64Range(lo, hi), 2), lo), hi)
	case "boolean":
		return gofakeit.Bool()
	}
	return nil
}

// numberBounds applies the schema's range over the given defaults; step is
// how far an exclusive bound is moved inward.
func numberBounds(s *Schema, lo, hi, step float64) (float64, float64) {
	if s.Minimum != nil {
		lo = *s.Minimum
		if s.ExclusiveMinimum {
			lo += step
		}
		hi = max(hi, lo+1000)
	}
	if s.Maximum != nil {
		hi = *s.Maximum
		if s.ExclusiveMaximum {
			hi -= step
		}
		if s.Minimum == nil {
			lo = min(lo, hi)
		}
	}
	return lo, max(lo, hi)
}

// fitLength adjusts free text to minLength/maxLength. Formatted strings are
// left alone: cutting a UUID doesn't make it a valid shorter one.
func fitLength(v string, s *Schema) string {
	if s.Format != "" {
		return v
	}
	if s.MinLength != nil {
		for int64(len(v)) < min(*s.MinLength, 1000) {
			v += gofakeit.Letter()
		}
	}
	if s.MaxLength != nil && int64(len(v)) > *s.MaxLength {
		v = v[:max(*s.MaxLength, 0)]
	}
	return v
}

func scaffoldFakeString(format string) string {
	switch format {
	case "uuid":
		return gofakeit.UUID()
	case "email":
		return gofakeit.Email()
	case "date":
		return gofakeit.Date().Format("2006-01-02")
	case "date-time":
		return gofakeit.Date().Format(time.RFC3339)
	case "uri", "url":
		return gofakeit.URL()
	case "hostname":
		return gofakeit.DomainName()
	case "ipv4":
		return gofakeit.IPv4Address()
	case "ipv6":
		return gofakeit.IPv6Address()
	case "byte":
		return base64.StdEncoding.EncodeToString([]byte(gofakeit.Word()))
	case "binary":
		return FilePlaceholder
	case "password":
		return gofakeit.Password(true, true, true, true, false, 12)
	default:
		return gofakeit.Word()
	}
}

func round(v float64, decimals int) float64 {
	mult := 1.0
	for range decimals {
		mult *= 10
	}
	return float64(int(v*mult+0.5)) / mult
}
