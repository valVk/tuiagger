package runner

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
)

// FetchSpec loads a spec for importing. It also returns the source in the
// form to remember: a file is found again from any directory.
func FetchSpec(source string) (string, []byte, *openapi.ParsedSpec, error) {
	if !strings.Contains(source, "://") {
		if rest, ok := strings.CutPrefix(source, "~/"); ok {
			if home, err := os.UserHomeDir(); err == nil {
				source = filepath.Join(home, rest)
			}
		}
		path, err := filepath.Abs(source)
		if err != nil {
			return source, nil, nil, err
		}
		source = path
	}
	fail := func(err error) (string, []byte, *openapi.ParsedSpec, error) {
		if !strings.Contains(err.Error(), source) {
			err = fmt.Errorf("%s: %w", source, err)
		}
		return source, nil, nil, err
	}
	data, err := openapi.Load(source)
	if err != nil {
		return fail(err)
	}
	parsed, err := openapi.Parse(data, source)
	if err != nil {
		return fail(err)
	}
	return source, data, parsed, nil
}

// SpecTitle is a spec's title as a one-line name.
func SpecTitle(spec *openapi.ParsedSpec) string {
	return cmp.Or(strings.Join(strings.Fields(request.Printable(spec.Spec.Info.Title)), " "), "API")
}
