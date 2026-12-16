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
	// PathParams fill {name} placeholders in Path.
	PathParams []KeyValuePair `json:"pathParams,omitempty"`
	// CollectionID is the Collection the request belongs to, or "".
	CollectionID string `json:"collectionId,omitempty"`
	// Auth is nil to use the collection's, or else the spec's own security.
	Auth *RequestAuth `json:"auth,omitempty"`
	Extras
}

// Collection is an API spec in a project, with its own authentication, variables and saved requests. Without a spec it is
// just a group of saved requests. Folders are the spec's tags and custom
// ones; requests outside of any have the tag "".
type Collection struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Spec is the local copy's path in the project directory, or "".
	Spec string `json:"spec,omitempty"`
	// Source is the path or URL the spec is updated from.
	Source string `json:"source,omitempty"`
	// Server is the index of the selected server.
	Server int `json:"server,omitempty"`
	// Servers are URLs the user added to those of the spec. CustomServer is
	// the selected one of them, "" if it is one of the spec's. A URL and not
	// an index, as an update of the spec may bring more or fewer servers.
	Servers      []string `json:"servers,omitempty"`
	CustomServer string   `json:"customServer,omitempty"`
	// Auth is nil to use what the spec asks for.
	Auth *RequestAuth `json:"auth,omitempty"`
	// Variables win over those of the active environment.
	Variables map[string]string `json:"variables,omitempty"`
}

// Kinds of RequestAuth.
const (
	AuthNone    = "none"
	AuthBearer  = "bearer"
	AuthBasic   = "basic"
	AuthAPIKey  = "apikey"
	AuthSchemes = "schemes"
)

// RequestAuth is a request's or collection's own authentication, replacing
// what the spec would apply.
type RequestAuth struct {
	Type string `json:"type"`
	// Value is the token, "user:password" or the key, depending on Type.
	Value string `json:"value,omitempty"`
	// Name and In (header, query, cookie) say where an API key goes.
	Name string `json:"name,omitempty"`
	In   string `json:"in,omitempty"`
	// Schemes names spec security schemes whose stored credentials are used.
	Schemes []string `json:"schemes,omitempty"`
}

// Extras is what happens around a request, for spec endpoints and manual
// requests alike.
type Extras struct {
	// Captures copy values from each response into the environment.
	Captures   []Capture `json:"captures,omitempty"`
	PreScript  string    `json:"preScript,omitempty"`
	PostScript string    `json:"postScript,omitempty"`
}

// IsEmpty reports whether nothing is configured.
func (e Extras) IsEmpty() bool {
	return len(e.Captures) == 0 && e.PreScript == "" && e.PostScript == ""
}

// Capture stores the response value at Path in Variable.
type Capture struct {
	Variable string `json:"variable"`
	Path     string `json:"path"`
}

// WithCapture returns the captures with path stored in variable, or no
// longer captured if variable is empty.
func (e Extras) WithCapture(path, variable string) []Capture {
	var out []Capture
	for _, c := range e.Captures {
		if c.Path != path && c.Variable != variable {
			out = append(out, c)
		}
	}
	if variable != "" {
		out = append(out, Capture{Variable: variable, Path: path})
	}
	return out
}

// HistoryEntry is one executed request as it was entered: {{variables}} are
// unresolved and credentials taken from auth.json are only named.
type HistoryEntry struct {
	ManualRequestState
	Time   string `json:"time"`
	URL    string `json:"url,omitempty"`
	Status int    `json:"status"`
	TimeMs int64  `json:"timeMs"`
	Error  string `json:"error,omitempty"`
}

type HistoryStore struct {
	Version string         `json:"version"`
	Entries []HistoryEntry `json:"entries"` // newest first
}

// Settings configures how requests are sent. The zero value is the default.
type Settings struct {
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
	// Proxy is a URL, "none", or empty to follow HTTP_PROXY and friends.
	Proxy       string `json:"proxy,omitempty"`
	InsecureTLS bool   `json:"insecureTLS,omitempty"`
	CACert      string `json:"caCert,omitempty"`
	ClientCert  string `json:"clientCert,omitempty"`
	ClientKey   string `json:"clientKey,omitempty"`
	NoRedirects bool   `json:"noRedirects,omitempty"`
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
	// CollectionID makes the tag a folder of that collection.
	CollectionID string `json:"collectionId,omitempty"`
}

type SavedRequestsStore struct {
	Version    string         `json:"version"`
	Requests   []SavedRequest `json:"requests"`
	CustomTags []CustomTag    `json:"customTags"`
	// Collections share the file with their requests, so that both change
	// together.
	Collections []Collection `json:"collections,omitempty"`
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
	Extras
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
