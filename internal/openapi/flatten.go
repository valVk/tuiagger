package openapi

import (
	"fmt"
	"slices"
)

// resolve follows a circular-reference placeholder to the real schema.
func (s *Schema) resolve() *Schema {
	if s != nil && s.Circular != nil {
		return s.Circular
	}
	return s
}

// Flatten returns s with everything that has a single meaning merged into
// one schema: allOf members are combined, and a oneOf/anyOf with exactly one
// non-null option (how OpenAPI 3.1 writes "nullable X") becomes that option.
// Real alternatives stay in OneOf/AnyOf. s itself is never modified.
func Flatten(s *Schema) *Schema { return flatten(s, nil) }

func flatten(s *Schema, active []*Schema) *Schema {
	s = s.resolve()
	if s == nil || slices.Contains(active, s) {
		return s
	}
	if len(s.AllOf) == 0 && len(s.OneOf) == 0 && len(s.AnyOf) == 0 {
		return s
	}
	active = append(slices.Clone(active), s)

	out := *s
	out.AllOf = nil
	for _, member := range s.AllOf {
		if member = member.resolve(); slices.Contains(active, member) {
			continue
		}
		m := *flatten(member, active)
		// A parent listing its own subtypes is the usual discriminator
		// pattern; the subtype being flattened must not inherit that list.
		if listsAny(m.OneOf, active) {
			m.OneOf = nil
		}
		if listsAny(m.AnyOf, active) {
			m.AnyOf = nil
		}
		out.absorb(&m)
	}

	for _, group := range []*[]*Schema{&out.OneOf, &out.AnyOf} {
		var options []*Schema
		for _, v := range *group {
			if r := v.resolve(); len(r.Type) == 1 && r.Type[0] == "null" {
				out.Nullable = true
				continue
			}
			options = append(options, v)
		}
		*group = options
		if len(options) == 1 && !slices.Contains(active, options[0].resolve()) {
			*group = nil
			out.absorb(flatten(options[0], active))
		}
	}
	return &out
}

func listsAny(list, wanted []*Schema) bool {
	return slices.ContainsFunc(list, func(s *Schema) bool { return slices.Contains(wanted, s.resolve()) })
}

// absorb merges other into s; what s already declares wins.
func (s *Schema) absorb(other *Schema) {
	if len(s.Type) == 0 {
		s.Type = other.Type
	}
	setIfEmpty(&s.Format, other.Format)
	setIfEmpty(&s.Title, other.Title)
	setIfEmpty(&s.Description, other.Description)
	setIfEmpty(&s.Pattern, other.Pattern)
	setIfEmpty(&s.Name, other.Name)
	setIfEmpty(&s.XMLName, other.XMLName)
	setIfEmpty(&s.ContentMediaType, other.ContentMediaType)
	setIfNil(&s.Default, other.Default)
	setIfNil(&s.Example, other.Example)
	setIfNil(&s.Const, other.Const)
	if len(s.Enum) == 0 {
		s.Enum = other.Enum
	}
	setPtr(&s.Items, other.Items)
	setPtr(&s.AdditionalProperties, other.AdditionalProperties)
	if s.Minimum == nil {
		s.Minimum, s.ExclusiveMinimum = other.Minimum, other.ExclusiveMinimum
	}
	if s.Maximum == nil {
		s.Maximum, s.ExclusiveMaximum = other.Maximum, other.ExclusiveMaximum
	}
	setPtr(&s.MultipleOf, other.MultipleOf)
	setPtr(&s.MinLength, other.MinLength)
	setPtr(&s.MaxLength, other.MaxLength)
	setPtr(&s.MinItems, other.MinItems)
	setPtr(&s.MaxItems, other.MaxItems)
	s.Nullable = s.Nullable || other.Nullable
	s.ReadOnly = s.ReadOnly || other.ReadOnly
	s.WriteOnly = s.WriteOnly || other.WriteOnly
	s.Deprecated = s.Deprecated || other.Deprecated
	if len(s.OneOf) == 0 {
		s.OneOf = other.OneOf
	}
	if len(s.AnyOf) == 0 {
		s.AnyOf = other.AnyOf
	}

	s.Properties = slices.Clone(s.Properties)
	for _, p := range other.Properties {
		if !slices.ContainsFunc(s.Properties, func(own Property) bool { return own.Name == p.Name }) {
			s.Properties = append(s.Properties, p)
		}
	}
	s.Required = slices.Clone(s.Required)
	for _, r := range other.Required {
		if !slices.Contains(s.Required, r) {
			s.Required = append(s.Required, r)
		}
	}
}

func setIfEmpty(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}

func setIfNil(dst *any, v any) {
	if *dst == nil {
		*dst = v
	}
}

func setPtr[T any](dst **T, v *T) {
	if *dst == nil {
		*dst = v
	}
}

// variants lists the alternatives of a flattened schema.
func (s *Schema) variants() []*Schema {
	if len(s.OneOf) > 0 {
		return s.OneOf
	}
	return s.AnyOf
}

// primaryType is the first non-null type, inferred from the schema's shape
// when none is declared.
func (s *Schema) primaryType() string {
	for _, t := range s.Type {
		if t != "null" {
			return t
		}
	}
	switch {
	case len(s.Properties) > 0 || s.AdditionalProperties != nil:
		return "object"
	case s.Items != nil:
		return "array"
	}
	return ""
}

// isBinary reports whether the value is raw file content: format: binary in
// 3.0, contentMediaType without an encoding in 3.1.
func isBinary(s *Schema) bool {
	return s.Format == "binary" || s.ContentMediaType == "application/octet-stream"
}

func enumStrings(values []any) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = fmt.Sprintf("%v", v)
	}
	return out
}
