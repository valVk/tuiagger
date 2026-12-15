package openapi

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var templateNameRe = regexp.MustCompile(`\{([^{}]+)\}`)

// Lint lists mistakes that commonly break clients and generators, in
// declaration order.
func Lint(spec *Spec) []string {
	var out []string
	report := func(where, format string, args ...any) {
		out = append(out, where+": "+fmt.Sprintf(format, args...))
	}

	if spec.Info.Title == "" {
		report("info", "title is missing")
	}
	if spec.Info.Version == "" {
		report("info", "version is missing")
	}

	schemes := map[string]SecurityScheme{}
	if spec.Components != nil {
		schemes = spec.Components.SecuritySchemes
	}
	checkSecurity := func(where string, requirements []SecurityRequirement) {
		for _, r := range requirements {
			for _, name := range slices.Sorted(maps.Keys(r)) {
				if _, ok := schemes[name]; !ok {
					report(where, "security scheme %q is not defined", name)
				}
			}
		}
	}
	checkSecurity("security", spec.Security)

	operationIDs := map[string]string{}
	for _, entry := range spec.Paths {
		if !strings.HasPrefix(entry.Path, "/") {
			report(entry.Path, "path must start with /")
		}
		var template []string
		for _, match := range templateNameRe.FindAllStringSubmatch(entry.Path, -1) {
			template = append(template, match[1])
		}
		for _, method := range entry.Item.methods() {
			op := entry.Item.Operations[method]
			where := strings.ToUpper(string(method)) + " " + entry.Path

			var declared []string
			for _, p := range op.Parameters {
				if p.In != "path" {
					continue
				}
				declared = append(declared, p.Name)
				if !slices.Contains(template, p.Name) {
					report(where, "path parameter %q is not in the path", p.Name)
				}
			}
			for _, name := range template {
				if !slices.Contains(declared, name) {
					report(where, "path parameter %q is not declared", name)
				}
			}
			if len(op.Responses) == 0 {
				report(where, "no responses are documented")
			}
			if op.OperationID != "" {
				if first, ok := operationIDs[op.OperationID]; ok {
					report(where, "operationId %q is already used by %s", op.OperationID, first)
				} else {
					operationIDs[op.OperationID] = where
				}
			}
			checkSecurity(where, op.Security)
		}
	}
	return out
}
