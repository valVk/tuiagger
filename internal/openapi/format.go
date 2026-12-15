package openapi

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Limits on a rendered schema outline. It is rebuilt on every frame and some
// specs have schemas that would expand to millions of lines.
const (
	maxFormatDepth = 6
	maxFormatLines = 400
	maxDescription = 80
)

// FormatSchema renders a Schema as an indented pseudo-JSON outline for
// display. Recursive references are shown by name instead of expanded.
func FormatSchema(s *Schema, indent int) string {
	f := &formatter{}
	out := f.format(s, indent)
	if lines := strings.Split(out, "\n"); len(lines) > maxFormatLines {
		return strings.Join(lines[:maxFormatLines], "\n") + "\n  ..."
	}
	return out
}

type formatter struct {
	lines     int
	ancestors []*Schema
}

func (f *formatter) format(s *Schema, indent int) string {
	if s == nil {
		return "null"
	}
	s = s.resolve()
	if slices.Contains(f.ancestors, s) {
		return schemaLabel(s) + " (recursive)"
	}
	if len(f.ancestors) >= maxFormatDepth || f.lines > maxFormatLines {
		return schemaLabel(s) + " {...}"
	}
	f.ancestors = append(f.ancestors, s)
	defer func() { f.ancestors = f.ancestors[:len(f.ancestors)-1] }()
	s = Flatten(s)

	var parts []string
	if body := f.shape(s, indent); body != "" {
		parts = append(parts, body)
	}
	if variants := s.variants(); len(variants) > 0 {
		parts = append(parts, f.variants(s, variants, indent))
	}
	if len(parts) == 0 {
		if s.Const != nil {
			return "const " + fmt.Sprintf("%v", s.Const)
		}
		if len(s.Enum) > 0 {
			return "enum: [" + strings.Join(enumStrings(s.Enum), ", ") + "]"
		}
		return "{}"
	}
	return strings.Join(parts, " & ")
}

// shape renders the schema apart from its oneOf/anyOf alternatives.
func (f *formatter) shape(s *Schema, indent int) string {
	spaces := strings.Repeat("  ", indent)
	switch primary := s.primaryType(); {
	case primary == "object" && (len(s.Properties) > 0 || s.AdditionalProperties != nil):
		lines := []string{"{"}
		for _, prop := range s.Properties {
			f.lines++
			if f.lines > maxFormatLines {
				lines = append(lines, spaces+"  ...")
				break
			}
			marker := ""
			if slices.Contains(s.Required, prop.Name) {
				marker = " *"
			}
			lines = append(lines, withNotes(
				fmt.Sprintf("%s  %q%s: %s", spaces, prop.Name, marker, f.format(prop.Schema, indent+1)),
				notes(prop.Schema)))
		}
		if s.AdditionalProperties != nil && f.lines <= maxFormatLines {
			lines = append(lines, spaces+"  [key: string]: "+f.format(s.AdditionalProperties, indent+1))
		}
		return strings.Join(append(lines, spaces+"}"), "\n") + nullSuffix(s)

	case primary == "array" && s.Items != nil:
		return "[" + f.format(s.Items, indent) + "]" + constraints(s) + nullSuffix(s)

	case primary != "":
		out := primary
		if s.Format != "" {
			out += "(" + s.Format + ")"
		}
		if len(s.Enum) > 0 {
			out += " enum: [" + strings.Join(enumStrings(s.Enum), ", ") + "]"
		}
		if s.Const != nil {
			out += " const " + fmt.Sprintf("%v", s.Const)
		}
		return out + constraints(s) + nullSuffix(s)
	}
	return ""
}

func (f *formatter) variants(s *Schema, variants []*Schema, indent int) string {
	keyword := "anyOf"
	if len(s.OneOf) > 0 {
		keyword = "oneOf"
	}
	spaces := strings.Repeat("  ", indent)
	lines := []string{keyword + " ("}
	for _, v := range variants {
		f.lines++
		if f.lines > maxFormatLines {
			lines = append(lines, spaces+"  ...")
			break
		}
		name := ""
		if r := v.resolve(); r.Name != "" && !slices.Contains(f.ancestors, r) {
			name = r.Name + " "
		}
		lines = append(lines, spaces+"  | "+name+f.format(v, indent+1))
	}
	return strings.Join(append(lines, spaces+")"), "\n")
}

func schemaLabel(s *Schema) string {
	if s.Name != "" {
		return s.Name
	}
	if t := s.primaryType(); t != "" {
		return t
	}
	return "schema"
}

func nullSuffix(s *Schema) string {
	if s.Nullable || (len(s.Type) > 1 && slices.Contains(s.Type, "null")) {
		return " | null"
	}
	return ""
}

func constraints(s *Schema) string {
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	var out []string
	if s.Minimum != nil {
		op := ">="
		if s.ExclusiveMinimum {
			op = ">"
		}
		out = append(out, op+num(*s.Minimum))
	}
	if s.Maximum != nil {
		op := "<="
		if s.ExclusiveMaximum {
			op = "<"
		}
		out = append(out, op+num(*s.Maximum))
	}
	if s.MultipleOf != nil {
		out = append(out, "multiple of "+num(*s.MultipleOf))
	}
	span := func(label string, lo, hi *int64) {
		switch {
		case lo != nil && hi != nil:
			out = append(out, fmt.Sprintf("%s %d..%d", label, *lo, *hi))
		case lo != nil:
			out = append(out, fmt.Sprintf("%s >=%d", label, *lo))
		case hi != nil:
			out = append(out, fmt.Sprintf("%s <=%d", label, *hi))
		}
	}
	span("length", s.MinLength, s.MaxLength)
	span("items", s.MinItems, s.MaxItems)
	if s.Pattern != "" {
		out = append(out, "pattern "+s.Pattern)
	}
	if s.Default != nil {
		out = append(out, fmt.Sprintf("default %v", s.Default))
	}
	if len(out) == 0 {
		return ""
	}
	return " <" + strings.Join(out, ", ") + ">"
}

// notes is a property's trailing comment: access flags and the first line of
// its description.
func notes(s *Schema) string {
	if s == nil {
		return ""
	}
	s = Flatten(s)
	var out []string
	if s.ReadOnly {
		out = append(out, "read-only")
	}
	if s.WriteOnly {
		out = append(out, "write-only")
	}
	if s.Deprecated {
		out = append(out, "deprecated")
	}
	desc, _, _ := strings.Cut(strings.TrimSpace(HTMLToPlainText(s.Description)), "\n")
	if r := []rune(desc); len(r) > maxDescription {
		desc = string(r[:maxDescription]) + "..."
	}
	if desc != "" {
		out = append(out, desc)
	}
	return strings.Join(out, ", ")
}

// withNotes puts the comment on the first line of a possibly multi-line
// property.
func withNotes(text, note string) string {
	if note == "" {
		return text
	}
	first, rest, multi := strings.Cut(text, "\n")
	first += "  // " + note
	if multi {
		return first + "\n" + rest
	}
	return first
}
