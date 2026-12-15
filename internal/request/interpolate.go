// Package request builds and executes HTTP requests from a resolved
// OpenAPI operation plus user-supplied parameter values, mirroring
// requestBuilder.ts / urlBuilder.ts / parameterCollector.ts / curlGenerator.ts
// / useRequest.ts's execute logic.
package request

import "regexp"

var envVarPattern = regexp.MustCompile(`\{\{([a-zA-Z_][a-zA-Z0-9_-]*)\}\}`)

// Interpolate fills in {{variable}} and {{fake.function(arguments)}}. What it
// fills in may contain both again, up to 10 levels deep. What it can't
// resolve stays as it is, see CheckFake.
func Interpolate(value string, envVars map[string]string) string {
	for range 10 {
		next := envVarPattern.ReplaceAllStringFunc(value, func(match string) string {
			if v, ok := envVars[match[2:len(match)-2]]; ok {
				return v
			}
			return match
		})
		next = fakePattern.ReplaceAllStringFunc(next, func(match string) string {
			call := fakePattern.FindStringSubmatch(match)
			if v, err := callFake(call[1], call[2]); err == nil {
				return v
			}
			return match
		})
		if next == value {
			break
		}
		value = next
	}
	return value
}
