package request

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/valVK/tuiagger/internal/storage"
)

// BaseURLVariable names the environment variable that supplies the host for
// specs whose server URL is relative or missing.
const BaseURLVariable = "baseUrl"

// BuildRequestURL joins baseURL and path (both may or may not have
// slashes) and appends enabled, non-empty query parameters, matching
// urlBuilder.ts's buildManualRequestUrl (the only one of its two exported
// builders actually used by the TS app — buildRequestUrl and
// extractPathParams are unreferenced dead code there and aren't ported).
func BuildRequestURL(baseURL, path string, queryParams []storage.KeyValuePair) (string, error) {
	baseWithSlash := baseURL
	if !strings.HasSuffix(baseWithSlash, "/") {
		baseWithSlash += "/"
	}
	relativePath := strings.TrimPrefix(path, "/")

	base, err := url.Parse(baseWithSlash)
	if err != nil {
		return "", err
	}
	full, err := base.Parse(relativePath)
	if err != nil {
		return "", err
	}

	// Appended by hand rather than through url.Values, which sorts keys and
	// would re-encode values that are already in wire format.
	var query []string
	if full.RawQuery != "" {
		query = append(query, full.RawQuery)
	}
	for _, p := range queryParams {
		if !p.Enabled || p.Key == "" {
			continue
		}
		value := p.Value
		if !p.Encoded {
			value = url.QueryEscape(value)
		}
		query = append(query, url.QueryEscape(p.Key)+"="+value)
	}
	full.RawQuery = strings.Join(query, "&")

	if full.Scheme == "" || full.Host == "" {
		return "", fmt.Errorf("server URL %q has no host: set a variable named %q in the active environment (i, then Tab to ENVIRONMENTS), e.g. http://localhost:8080", baseURL, BaseURLVariable)
	}

	return full.String(), nil
}
