package request

import (
	"net/url"
	"slices"
	"strings"

	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/storage"
)

// ParameterCollector merges spec-defined parameters with user-added custom
// ones into query/header/path values, matching parameterCollector.ts.
type ParameterCollector struct {
	SpecParams      []openapi.Parameter
	CustomParams    []storage.CustomParameter
	DisabledParams  []string
	ParameterValues map[string]string
	EnvVars         map[string]string
}

func (c *ParameterCollector) disabled(name string) bool {
	return slices.Contains(c.DisabledParams, name)
}

// specValue is what will be sent for p: the entered value, or p's default.
func (c *ParameterCollector) specValue(p openapi.Parameter) string {
	value := c.ParameterValues[p.Name]
	if value == "" {
		value = ValueText(p.DefaultValue())
	}
	return Interpolate(value, c.EnvVars)
}

func (c *ParameterCollector) collect(in string) []storage.KeyValuePair {
	var params []storage.KeyValuePair

	for _, p := range c.SpecParams {
		if p.In != in || c.disabled(p.Name) {
			continue
		}
		if value := c.specValue(p); value != "" {
			params = append(params, serializeParam(p, value)...)
		}
	}

	for _, p := range c.CustomParams {
		if p.In != in || !p.Enabled || p.Name == "" {
			continue
		}
		params = append(params, storage.KeyValuePair{ID: p.ID, Key: p.Name, Value: Interpolate(p.Value, c.EnvVars), Enabled: true})
	}

	return params
}

// QueryParams returns enabled query-string parameters (spec + custom).
func (c *ParameterCollector) QueryParams() []storage.KeyValuePair { return c.collect("query") }

// HeaderParams returns enabled header parameters (spec + custom).
func (c *ParameterCollector) HeaderParams() []storage.KeyValuePair { return c.collect("header") }

// CookieParams returns enabled cookie parameters (spec + custom).
func (c *ParameterCollector) CookieParams() []storage.KeyValuePair { return c.collect("cookie") }

// Problems lists what is wrong with the spec parameters' values. Disabling a
// parameter skips its checks, so a deliberately invalid request is still
// possible with a custom row.
func (c *ParameterCollector) Problems() []string {
	var out []string
	for _, p := range c.SpecParams {
		if c.disabled(p.Name) {
			continue
		}
		if msg := validateParam(p, c.specValue(p)); msg != "" {
			out = append(out, p.Name+" ("+p.In+"): "+msg)
		}
	}
	return out
}

// ApplyPathParams interpolates {{env}} references in path, then substitutes
// {name} placeholders with interpolated,
// URL-escaped parameter values (spec + custom).
func (c *ParameterCollector) ApplyPathParams(path string) string {
	result := Interpolate(path, c.EnvVars)

	for _, p := range c.SpecParams {
		if p.In != "path" || c.disabled(p.Name) {
			continue
		}
		result = strings.ReplaceAll(result, "{"+p.Name+"}", serializePathParam(p, c.specValue(p)))
	}

	for _, p := range c.CustomParams {
		if p.In != "path" || !p.Enabled || p.Name == "" {
			continue
		}
		result = strings.ReplaceAll(result, "{"+p.Name+"}", url.PathEscape(Interpolate(p.Value, c.EnvVars)))
	}

	return result
}
