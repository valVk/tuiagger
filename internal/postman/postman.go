// Package postman reads Postman collection (v2.0, v2.1) and environment
// exports.
package postman

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/storage"
)

// Kind tells Postman's export files apart.
type Kind int

const (
	NotPostman Kind = iota
	CollectionFile
	EnvironmentFile
)

// Detect reports what data is, if it is a Postman export at all.
func Detect(data []byte) Kind {
	var probe struct {
		Info struct {
			Schema    string `json:"schema"`
			PostmanID string `json:"_postman_id"`
		} `json:"info"`
		Item   json.RawMessage `json:"item"`
		Values json.RawMessage `json:"values"`
		Name   string          `json:"name"`
		// Wrapped is how the Postman API returns a collection.
		Wrapped json.RawMessage `json:"collection"`
	}
	if json.Unmarshal(data, &probe) != nil {
		return NotPostman
	}
	switch {
	case probe.Item != nil && (probe.Info.PostmanID != "" || strings.Contains(probe.Info.Schema, "postman")):
		return CollectionFile
	case probe.Wrapped != nil && Detect(probe.Wrapped) == CollectionFile:
		return CollectionFile
	case strings.HasPrefix(string(probe.Values), "[") && probe.Name != "":
		return EnvironmentFile
	}
	return NotPostman
}

// Collection is a converted Postman collection. Folders became tags.
type Collection struct {
	Name      string
	Requests  []storage.SavedRequest
	Tags      []string
	Variables map[string]string
	// Scripts counts the requests that run scripts.
	Scripts int
	// Warnings list what couldn't be carried over.
	Warnings []string
}

// text accepts any JSON scalar: Postman isn't strict about types.
type text string

func (t *text) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) == nil {
		*t = text(s)
		return nil
	}
	*t = text(data)
	return nil
}

type field struct {
	Key      string          `json:"key"`
	Value    text            `json:"value"`
	Disabled bool            `json:"disabled"`
	Enabled  *bool           `json:"enabled"` // environments
	Type     string          `json:"type"`
	Src      json.RawMessage `json:"src"`
}

type item struct {
	Name     string          `json:"name"`
	Item     []item          `json:"item"`
	Request  json.RawMessage `json:"request"`
	Auth     *auth           `json:"auth"`
	Event    []event         `json:"event"`
	Variable []field         `json:"variable"`
}

type event struct {
	Listen   string `json:"listen"`
	Disabled bool   `json:"disabled"`
	Script   struct {
		Exec json.RawMessage `json:"exec"`
	} `json:"script"`
}

type postmanRequest struct {
	Method string          `json:"method"`
	Header json.RawMessage `json:"header"`
	URL    json.RawMessage `json:"url"`
	Auth   *auth           `json:"auth"`
	Body   *struct {
		Mode       string  `json:"mode"`
		Raw        string  `json:"raw"`
		URLEncoded []field `json:"urlencoded"`
		FormData   []field `json:"formdata"`
		GraphQL    struct {
			Query     string `json:"query"`
			Variables text   `json:"variables"`
		} `json:"graphql"`
		Options struct {
			Raw struct {
				Language string `json:"language"`
			} `json:"raw"`
		} `json:"options"`
		Disabled bool `json:"disabled"`
	} `json:"body"`
}

// auth holds parameters per type as a list (v2.1) or an object (v2.0).
type auth struct {
	Type   string
	Params map[string]string
}

func (a *auth) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil // null, or something unknown: no auth
	}
	_ = json.Unmarshal(raw["type"], &a.Type)
	a.Params = map[string]string{}
	var list []field
	if json.Unmarshal(raw[a.Type], &list) == nil {
		for _, f := range list {
			a.Params[f.Key] = string(f.Value)
		}
		return nil
	}
	var object map[string]text
	if json.Unmarshal(raw[a.Type], &object) == nil {
		for key, value := range object {
			a.Params[key] = string(value)
		}
	}
	return nil
}

// ParseCollection converts a collection export.
func ParseCollection(data []byte) (*Collection, error) {
	var root struct {
		item
		Info struct {
			Name string `json:"name"`
		} `json:"info"`
		Collection json.RawMessage `json:"collection"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("Postman collection: %w", err)
	}
	if root.Item == nil && root.Collection != nil {
		return ParseCollection(root.Collection)
	}
	if root.Item == nil {
		return nil, errors.New("Postman collection: no items")
	}
	c := &Collection{Name: root.Info.Name, Variables: variables(root.Variable)}
	c.walk(root.Item, nil, inherited{auth: root.Auth, pre: scripts(root.Event, "prerequest"), post: scripts(root.Event, "test")})
	return c, nil
}

// ParseEnvironment converts an environment export.
func ParseEnvironment(data []byte) (storage.Environment, error) {
	var env struct {
		Name   string  `json:"name"`
		Values []field `json:"values"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return storage.Environment{}, fmt.Errorf("Postman environment: %w", err)
	}
	return storage.Environment{Name: env.Name, Variables: variables(env.Values)}, nil
}

func variables(fields []field) map[string]string {
	out := map[string]string{}
	for _, f := range fields {
		if f.Key != "" && !f.Disabled && (f.Enabled == nil || *f.Enabled) {
			out[f.Key] = string(f.Value)
		}
	}
	return out
}

// inherited is what folders pass on to their requests.
type inherited struct {
	auth      *auth
	pre, post []string
}

func (c *Collection) walk(items []item, folders []string, in inherited) {
	for _, it := range items {
		next := inherited{
			auth: in.auth,
			pre:  slices.Concat(in.pre, scripts(it.Event, "prerequest")),
			post: slices.Concat(in.post, scripts(it.Event, "test")),
		}
		if it.Auth != nil && it.Auth.Type != "" {
			next.auth = it.Auth
		}
		if it.Request == nil {
			c.walk(it.Item, append(slices.Clone(folders), it.Name), next)
			continue
		}
		c.add(it, folders, next)
	}
}

func (c *Collection) add(it item, folders []string, in inherited) {
	warn := func(format string, args ...any) {
		c.Warnings = append(c.Warnings, it.Name+": "+fmt.Sprintf(format, args...))
	}
	var req postmanRequest
	var shorthand string
	if json.Unmarshal(it.Request, &shorthand) == nil {
		req.URL = it.Request
	} else if err := json.Unmarshal(it.Request, &req); err != nil {
		warn("not imported: %v", err)
		return
	}

	out := storage.SavedRequest{Name: it.Name, Tag: "default"}
	if len(folders) > 0 {
		out.Tag = strings.Join(folders, " / ")
	}
	if !slices.Contains(c.Tags, out.Tag) {
		c.Tags = append(c.Tags, out.Tag)
	}
	out.Method = strings.ToUpper(req.Method)
	if out.Method == "" {
		out.Method = "GET"
	}
	out.Path, out.PathParams, out.QueryParams = parseURL(req.URL)
	out.Headers = headers(req.Header)

	if req.Auth != nil && req.Auth.Type != "" {
		in.auth = req.Auth
	}
	if in.auth != nil {
		var ok bool
		if out.Auth, ok = convertAuth(*in.auth); !ok {
			warn("%s authentication is not supported", in.auth.Type)
		}
	}
	out.PreScript, out.PostScript = joinScripts(in.pre), joinScripts(in.post)
	if out.PreScript != "" || out.PostScript != "" {
		c.Scripts++
	}

	out.ContentType = "application/json"
	if b := req.Body; b != nil && !b.Disabled {
		switch b.Mode {
		case "raw", "":
			out.Body = b.Raw
			out.ContentType = rawContentType(&out, b.Options.Raw.Language)
		case "urlencoded":
			out.ContentType = "application/x-www-form-urlencoded"
			out.Body = formLines(b.URLEncoded, warn)
		case "formdata":
			out.ContentType = bodyformat.Multipart
			out.Body = formLines(b.FormData, warn)
			// Building the body creates the header with its boundary.
			out.Headers = slices.DeleteFunc(out.Headers, isContentType)
		case "file":
			out.ContentType = "application/octet-stream"
			out.Body = filePlaceholder
			warn("choose the file to send in the body")
		case "graphql":
			body := map[string]any{"query": b.GraphQL.Query}
			if v := strings.TrimSpace(string(b.GraphQL.Variables)); json.Valid([]byte(v)) && v != "" {
				body["variables"] = json.RawMessage(v)
			}
			out.Body = bodyformat.Encode("application/json", body)
		default:
			warn("%s bodies are not supported", b.Mode)
		}
	}
	c.Requests = append(c.Requests, out)
}

// filePlaceholder replaces file references: a collection made by someone
// else must not choose which of the user's files are uploaded.
const filePlaceholder = "@path/to/file"

func formLines(fields []field, warn func(string, ...any)) string {
	var lines []string
	for _, f := range fields {
		if f.Disabled {
			continue
		}
		value := string(f.Value)
		switch {
		case f.Type == "file":
			value = filePlaceholder
			warn("choose the file to send as %s", f.Key)
		case strings.Contains(value, "\n"):
			value = strings.Join(strings.Fields(value), " ")
			warn("line breaks in %s were replaced by spaces", f.Key)
			fallthrough
		default:
			if strings.HasPrefix(value, "@") {
				value = `\` + value
			}
		}
		lines = append(lines, strings.ReplaceAll(f.Key, "\n", " ")+"="+value)
	}
	return strings.Join(lines, "\n")
}

func isContentType(h storage.KeyValuePair) bool { return strings.EqualFold(h.Key, "Content-Type") }

// rawContentType picks the editing format of a raw body. A type the builder
// has no format for is sent through an explicit header.
func rawContentType(req *storage.SavedRequest, language string) string {
	contentType := map[string]string{"xml": "application/xml", "text": "text/plain", "html": "text/html", "javascript": "application/javascript"}[language]
	if i := slices.IndexFunc(req.Headers, func(h storage.KeyValuePair) bool { return isContentType(h) && h.Enabled }); i >= 0 {
		contentType = req.Headers[i].Value
	} else if contentType != "" && contentType != "application/xml" && req.Body != "" {
		req.Headers = append(req.Headers, pair("Content-Type", contentType, true))
	}
	if bodyformat.IsXML(contentType) {
		return "application/xml"
	}
	return "application/json"
}

func pair(key, value string, enabled bool) storage.KeyValuePair {
	return storage.KeyValuePair{ID: uuid.NewString(), Key: key, Value: value, Enabled: enabled}
}

func pairs(fields []field) []storage.KeyValuePair {
	var out []storage.KeyValuePair
	for _, f := range fields {
		if f.Key != "" {
			out = append(out, pair(f.Key, string(f.Value), !f.Disabled))
		}
	}
	return out
}

// headers accepts a list or, as in v2.0, "Name: value" lines.
func headers(raw json.RawMessage) []storage.KeyValuePair {
	var list []field
	if json.Unmarshal(raw, &list) == nil {
		return pairs(list)
	}
	var lines string
	_ = json.Unmarshal(raw, &lines)
	var out []storage.KeyValuePair
	for line := range strings.SplitSeq(lines, "\n") {
		if key, value, ok := strings.Cut(line, ":"); ok {
			out = append(out, pair(strings.TrimSpace(key), strings.TrimSpace(value), true))
		}
	}
	return out
}

var pathVariableRe = regexp.MustCompile(`/:([^/]+)`)

// parseURL splits a URL given as text or as an object, turning :name path
// segments into {name} placeholders.
func parseURL(raw json.RawMessage) (path string, pathParams, query []storage.KeyValuePair) {
	var u struct {
		Raw      string          `json:"raw"`
		Protocol string          `json:"protocol"`
		Host     json.RawMessage `json:"host"`
		Path     json.RawMessage `json:"path"`
		Port     text            `json:"port"`
		Query    []field         `json:"query"`
		Variable []struct {
			field
			ID string `json:"id"` // v2.0
		} `json:"variable"`
	}
	if json.Unmarshal(raw, &u.Raw) != nil {
		_ = json.Unmarshal(raw, &u)
	}
	if u.Raw == "" {
		u.Raw = joinParts(u.Host, ".")
		if u.Protocol != "" {
			u.Raw = u.Protocol + "://" + u.Raw
		}
		if u.Port != "" {
			u.Raw += ":" + string(u.Port)
		}
		if p := joinParts(u.Path, "/"); p != "" {
			u.Raw += "/" + strings.TrimPrefix(p, "/")
		}
	}
	full, _, _ := strings.Cut(u.Raw, "#")
	path, queryText, _ := strings.Cut(full, "?")
	query = pairs(u.Query)
	if u.Query == nil {
		for part := range strings.SplitSeq(queryText, "&") {
			if part != "" {
				key, value, _ := strings.Cut(part, "=")
				query = append(query, pair(key, value, true))
			}
		}
	}

	// Postman sends requests without a scheme over http.
	if path != "" && !strings.Contains(path, "://") && !strings.HasPrefix(path, "{{") && !strings.HasPrefix(path, "/") {
		path = "http://" + path
	}
	values := map[string]string{}
	for _, v := range u.Variable {
		key := v.Key
		if key == "" {
			key = v.ID
		}
		values[key] = string(v.Value)
	}
	scheme, rest, hasScheme := strings.Cut(path, "://")
	if !hasScheme {
		scheme, rest = "", path
	}
	for _, match := range pathVariableRe.FindAllStringSubmatch(rest, -1) {
		if !slices.ContainsFunc(pathParams, func(p storage.KeyValuePair) bool { return p.Key == match[1] }) {
			pathParams = append(pathParams, pair(match[1], values[match[1]], true))
		}
	}
	rest = pathVariableRe.ReplaceAllString(rest, "/{$1}")
	if hasScheme {
		rest = scheme + "://" + rest
	}
	return rest, pathParams, query
}

// joinParts reads a host or path given as text or as a list of segments.
func joinParts(raw json.RawMessage, separator string) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var segments []text
	_ = json.Unmarshal(raw, &segments)
	parts := make([]string, len(segments))
	for i, segment := range segments {
		parts[i] = string(segment)
	}
	return strings.Join(parts, separator)
}

func convertAuth(a auth) (*storage.RequestAuth, bool) {
	switch a.Type {
	case "noauth":
		return &storage.RequestAuth{Type: storage.AuthNone}, true
	case "bearer":
		return &storage.RequestAuth{Type: storage.AuthBearer, Value: a.Params["token"]}, true
	case "oauth2":
		return &storage.RequestAuth{Type: storage.AuthBearer, Value: a.Params["accessToken"]}, a.Params["accessToken"] != ""
	case "basic":
		return &storage.RequestAuth{Type: storage.AuthBasic, Value: a.Params["username"] + ":" + a.Params["password"]}, true
	case "apikey":
		in := a.Params["in"]
		if in == "" {
			in = "header"
		}
		return &storage.RequestAuth{Type: storage.AuthAPIKey, Name: a.Params["key"], Value: a.Params["value"], In: in}, true
	}
	return nil, false
}

func scripts(events []event, listen string) []string {
	var out []string
	for _, e := range events {
		if e.Listen != listen || e.Disabled {
			continue
		}
		var source string
		if json.Unmarshal(e.Script.Exec, &source) != nil {
			var lines []string
			_ = json.Unmarshal(e.Script.Exec, &lines)
			source = strings.Join(lines, "\n")
		}
		if source = strings.TrimSpace(strings.ReplaceAll(source, "\r\n", "\n")); source != "" {
			out = append(out, source)
		}
	}
	return out
}

// joinScripts combines collection, folder and request scripts. Each gets its
// own function scope, since they may declare the same names.
func joinScripts(sources []string) string {
	if len(sources) <= 1 {
		return strings.Join(sources, "")
	}
	parts := make([]string, len(sources))
	for i, source := range sources {
		parts[i] = "(function () {\n" + source + "\n})();"
	}
	return strings.Join(parts, "\n\n")
}

// Merge adds the collection's requests to a store, skipping those that are
// already there, and puts its variables into an environment of the same
// name. It returns how many requests were added.
func (c *Collection) Merge(store *storage.Store) (int, error) {
	saved := store.LoadSavedRequests()
	added := 0
	for _, r := range c.Requests {
		exists := slices.ContainsFunc(saved.Requests, func(s storage.SavedRequest) bool {
			return s.Name == r.Name && s.Tag == r.Tag && s.Method == r.Method && s.Path == r.Path
		})
		if exists {
			continue
		}
		if _, err := store.AddSavedRequest(r); err != nil {
			return added, err
		}
		added++
	}
	for _, tag := range c.Tags {
		if tag != "default" {
			if err := store.AddCustomTag(storage.CustomTag{Name: tag}); err != nil {
				return added, err
			}
		}
	}
	if len(c.Variables) == 0 {
		return added, nil
	}
	return added, MergeEnvironment(store, storage.Environment{Name: c.Name, Variables: c.Variables})
}

// MergeEnvironment adds env to the store, or its variables to the
// environment of that name. It becomes active if no other one is.
func MergeEnvironment(store *storage.Store, env storage.Environment) error {
	envs := store.LoadEnvironments()
	i := slices.IndexFunc(envs.Environments, func(e storage.Environment) bool { return e.Name == env.Name })
	if i < 0 {
		i = len(envs.Environments)
		envs.Environments = append(envs.Environments, storage.Environment{Name: env.Name})
	}
	if envs.Environments[i].Variables == nil {
		envs.Environments[i].Variables = map[string]string{}
	}
	maps.Copy(envs.Environments[i].Variables, env.Variables)
	if envs.ActiveIndex < 0 || envs.ActiveIndex >= len(envs.Environments) {
		envs.ActiveIndex = i
	}
	return store.SaveEnvironments(envs)
}
