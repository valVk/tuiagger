// Package storage mirrors types/request.ts's persisted-store shapes and
// utils/persistence.ts + utils/collectionResolver.ts's load/save/resolve
// behavior, with one deliberate fix: every store (including saved requests)
// is now written atomically. The TS version's saveSavedRequests skipped the
// tmp-then-rename dance the other three stores used — a real crash-safety
// gap, not just style drift (see architecture review Candidate D).
package storage

type KeyValuePair struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
	// Encoded marks a query value that is already percent-encoded, for
	// parameter styles whose delimiters must stay literal. Never persisted.
	Encoded bool `json:"-"`
}

type ManualRequestState struct {
	Method      string         `json:"method"`
	Path        string         `json:"path"`
	QueryParams []KeyValuePair `json:"queryParams"`
	Headers     []KeyValuePair `json:"headers"`
	Body        string         `json:"body"`
	// ContentType holds a content-type string (e.g. "application/json",
	// "application/x-www-form-urlencoded"). The JSON tag stays "bodyType"
	// — its pre-rename name — so saved-requests.json files written before
	// this field held content types (see indexOfContentType's doc
	// comment) still round-trip.
	ContentType string `json:"bodyType"`
}

type SavedRequest struct {
	ManualRequestState
	ID        string `json:"id"`
	Name      string `json:"name"`
	Tag       string `json:"tag"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type CustomTag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type SavedRequestsStore struct {
	Version    string         `json:"version"`
	Requests   []SavedRequest `json:"requests"`
	CustomTags []CustomTag    `json:"customTags"`
}

// CustomParameter is a user-added parameter not present in the spec.
type CustomParameter struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	In      string `json:"in"` // query | header | path | cookie
	Enabled bool   `json:"enabled"`
}

// DefaultContentType is the sentinel value for
// EndpointOverride.ContentType meaning "no explicit selection persisted,
// default to whichever the endpoint's declared content types put first"
// — not "application/json" specifically, and not "the empty string was
// deliberately chosen as a content type" (not a real value, so that
// reading is never possible). Named so read and write sites reference the
// convention explicitly instead of a bare "" that could be reintroduced
// by accident with an unrelated meaning.
const DefaultContentType = ""

type EndpointOverride struct {
	Params         map[string]string `json:"params"`
	CustomParams   []CustomParameter `json:"customParams"`
	DisabledParams []string          `json:"disabledParams"`
	Body           string            `json:"body,omitempty"`
	// ContentType holds the body's format, e.g. "application/json",
	// "application/x-www-form-urlencoded", "application/xml", or
	// DefaultContentType — see its doc comment.
	ContentType    string `json:"contentType,omitempty"`
	OverridePath   string `json:"overridePath,omitempty"`
	OverrideMethod string `json:"overrideMethod,omitempty"`
	LastUsed       string `json:"lastUsed"`
}

type OverridesStore struct {
	Version   string                      `json:"version"`
	Endpoints map[string]EndpointOverride `json:"endpoints"`
}

type AuthStore struct {
	Version     string            `json:"version"`
	Credentials map[string]string `json:"credentials"`
	// OAuth remembers what was entered to obtain each scheme's token.
	OAuth map[string]OAuthClient `json:"oauth,omitempty"`
}

// OAuthClient is the client configuration of one oauth2/openIdConnect
// scheme. The resulting access token is stored in AuthStore.Credentials.
type OAuthClient struct {
	ClientID     string `json:"clientId,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
	Username     string `json:"username,omitempty"`
	Scopes       string `json:"scopes,omitempty"`
}

type Environment struct {
	Name      string            `json:"name"`
	Variables map[string]string `json:"variables"`
}

type EnvironmentsStore struct {
	Version      string        `json:"version"`
	Environments []Environment `json:"environments"`
	ActiveIndex  int           `json:"activeIndex"`
}

func defaultSavedRequestsStore() SavedRequestsStore {
	return SavedRequestsStore{Version: "1.0", Requests: []SavedRequest{}, CustomTags: []CustomTag{}}
}

func defaultOverridesStore() OverridesStore {
	return OverridesStore{Version: "1.0", Endpoints: map[string]EndpointOverride{}}
}

func defaultAuthStore() AuthStore {
	return AuthStore{Version: "1.0", Credentials: map[string]string{}}
}

func defaultEnvironmentsStore() EnvironmentsStore {
	return EnvironmentsStore{Version: "1.0", Environments: []Environment{}, ActiveIndex: -1}
}
