package request

import (
	"fmt"
	"strings"

	"github.com/valVK/tuiagger/internal/bodyformat"
)

// InterpolateBody fills in {{variables}} in an editable body. In formats
// written as "name=value" lines a variable may only change its own value: it
// can hold text taken from a response, which must not add fields or attach
// a file.
func InterpolateBody(contentType, body string, envVars map[string]string) (string, error) {
	isForm := contentType == bodyformat.Multipart || strings.HasPrefix(contentType, "application/x-www-form-urlencoded")
	if !isForm && !bodyformat.IsBinary(contentType) {
		return Interpolate(body, envVars), nil
	}
	if !isForm {
		return keepText(body, Interpolate(body, envVars)), nil
	}
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		name, value, hasValue := strings.Cut(line, "=")
		newName, newValue := Interpolate(name, envVars), Interpolate(value, envVars)
		if strings.Contains(newName+newValue, "\n") || strings.Contains(newName, "=") && newName != name {
			return "", fmt.Errorf("body field %q: the variable's value can't be used in a form", strings.TrimSpace(name))
		}
		lines[i] = newName
		if hasValue {
			if contentType == bodyformat.Multipart {
				newValue = keepText(value, newValue)
			}
			lines[i] += "=" + newValue
		}
	}
	return strings.Join(lines, "\n"), nil
}

// keepText escapes the leading @ of an interpolated value unless it was
// typed.
func keepText(typed, interpolated string) string {
	if strings.HasPrefix(strings.TrimSpace(interpolated), "@") && !strings.HasPrefix(strings.TrimSpace(typed), "@") {
		return `\` + strings.TrimSpace(interpolated)
	}
	return interpolated
}

// FileRefs lists the files an editable body would attach.
func FileRefs(contentType, body string) []string {
	var out []string
	add := func(value string) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(value), "@"); ok {
			out = append(out, path)
		}
	}
	switch {
	case contentType == bodyformat.Multipart:
		for line := range strings.SplitSeq(body, "\n") {
			_, value, _ := strings.Cut(line, "=")
			add(value)
		}
	case bodyformat.IsBinary(contentType):
		add(body)
	}
	return out
}
