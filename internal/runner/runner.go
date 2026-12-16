// Package runner executes one request with everything configured around it:
// environment variables, authentication, scripts and captures. The TUI and
// the headless "tuiagger run" share it, so a request behaves the same in
// both.
package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/jsonpath"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/storage"
)

// Environment is a set of variables; Name is empty if none is active.
type Environment struct {
	Name string
	Vars map[string]string
}

// ActiveEnvironment loads the environment selected in the info panel.
func ActiveEnvironment(store *storage.Store) Environment {
	if store == nil {
		return Environment{}
	}
	s := store.LoadEnvironments()
	if s.ActiveIndex < 0 || s.ActiveIndex >= len(s.Environments) {
		return Environment{}
	}
	active := s.Environments[s.ActiveIndex]
	return Environment{Name: active.Name, Vars: active.Variables}
}

// Credentials loads the stored credentials for the security schemes of a
// collection's spec, or of the first one if collectionID is "".
func Credentials(store *storage.Store, collectionID string) map[string]string {
	if store == nil {
		return nil
	}
	all := store.LoadAuth().Credentials
	if collectionID == "" {
		return all
	}
	own := map[string]string{}
	for key, credential := range all {
		if name, ok := strings.CutPrefix(key, storage.CollectionPath(collectionID, "")); ok {
			own[name] = credential
		}
	}
	return own
}

// Request is a request as entered, with {{references}} unresolved.
type Request struct {
	// Name is what scripts see as pm.info.requestName.
	Name         string
	Method       string
	Path         string
	SpecParams   []openapi.Parameter
	ParamValues  map[string]string
	Disabled     []string
	CustomParams []storage.CustomParameter
	Body         string
	ContentType  string
	Accept       string

	Servers []openapi.Server
	Server  int

	// Security applies unless Auth replaces it. Credentials are those for
	// the request's own spec.
	Security    []openapi.SecurityRequirement
	Schemes     map[string]openapi.SecurityScheme
	Credentials map[string]string
	Auth        *storage.RequestAuth

	// CollectionID names the collection the request belongs to. Whoever
	// runs the request looks it up, like Credentials; nil means it has none.
	CollectionID string
	Collection   *storage.Collection
	// Global is the project's first API. Requests in other collections share
	// its credentials, as long as they go to its server.
	Global Global

	// Public marks an operation documented to need no credentials.
	Public bool

	storage.Extras
}

// Global is the part of the project's first API that others share.
type Global struct {
	Schemes     map[string]openapi.SecurityScheme
	Credentials map[string]string
	Servers     []openapi.Server
	Server      int
	Variables   map[string]string
	// baseURL is Servers resolved without the request's collection's variables.
	baseURL string
}

// GlobalOf describes the project's first API, whose settings are in first.
func GlobalOf(spec *openapi.Spec, first *storage.Collection, credentials map[string]string) Global {
	g := Global{Credentials: credentials}
	g.Servers, g.Server = Servers(spec, first)
	if first != nil {
		g.Variables = first.Variables
	}
	if spec.Components != nil {
		g.Schemes = spec.Components.SecuritySchemes
	}
	return g
}

// SameScheme reports whether a credential for one scheme suits the other.
func SameScheme(a, b openapi.SecurityScheme) bool {
	return a.Type == b.Type && strings.EqualFold(a.Scheme, b.Scheme) && a.In == b.In && a.Name == b.Name
}

// LoadSpec reads a collection's spec, nil if it has none.
func LoadSpec(store *storage.Store, c storage.Collection) (*openapi.ParsedSpec, error) {
	path := store.CollectionSpecPath(c)
	if path == "" {
		return nil, nil
	}
	data, err := openapi.Load(path)
	if err != nil {
		return nil, err
	}
	// Relative servers and $refs are relative to where it came from.
	return openapi.Parse(data, c.Source)
}

// Servers returns the servers to choose from and the index of the one c has
// selected. c may be nil.
func Servers(spec *openapi.Spec, c *storage.Collection) ([]openapi.Server, int) {
	switch {
	case c == nil:
		return spec.Servers, 0
	case c.CustomServer != "":
		return []openapi.Server{{URL: c.CustomServer}}, 0
	}
	return spec.Servers, c.Server
}

var singleBraces = regexp.MustCompile(`(^|[^{])\{([\w.-]+)\}([^}]|$)`)

// ServerURL checks and completes a server URL entered by the user. Variables
// may be written {name}, like in a spec.
func ServerURL(text string) (string, error) {
	text = strings.TrimSpace(text)
	for singleBraces.MatchString(text) {
		text = singleBraces.ReplaceAllString(text, "$1{{$2}}$3")
	}
	if strings.HasPrefix(text, "{{") {
		return text, nil // the variable may hold all of it
	}
	scheme, host, ok := strings.Cut(text, "://")
	if !ok || (scheme != "http" && scheme != "https") || host == "" || strings.HasPrefix(host, "/") || strings.ContainsAny(text, " ?#") {
		return "", errors.New("a server URL looks like https://api.example.com or http://localhost:{port}/v1")
	}
	return strings.TrimRight(text, "/"), nil
}

// FromSaved prepares a saved or manual request against a spec and the server
// selected in c, see Servers.
func FromSaved(name string, saved storage.ManualRequestState, spec *openapi.Spec, c *storage.Collection, credentials map[string]string) Request {
	req := Request{
		Name: name, Method: saved.Method, Path: saved.Path, CustomParams: CustomParams(saved),
		Body: saved.Body, ContentType: saved.ContentType,
		Security: spec.EffectiveSecurity(nil), Credentials: credentials, Auth: saved.Auth, CollectionID: saved.CollectionID, Extras: saved.Extras,
	}
	req.Servers, req.Server = Servers(spec, c)
	if req.Method == "" {
		req.Method = "GET"
	}
	if !strings.Contains(req.ContentType, "/") { // files of early versions say "json"
		req.ContentType = "application/json"
	}
	if spec.Components != nil {
		req.Schemes = spec.Components.SecuritySchemes
	}
	return req
}

// CustomParams lists a saved request's parameters and headers as rows.
func CustomParams(saved storage.ManualRequestState) []storage.CustomParameter {
	var out []storage.CustomParameter
	add := func(in string, pairs []storage.KeyValuePair) {
		for _, p := range pairs {
			out = append(out, storage.CustomParameter{ID: p.ID, Name: p.Key, Value: p.Value, In: in, Enabled: p.Enabled})
		}
	}
	add("path", saved.PathParams)
	add("query", saved.QueryParams)
	add("header", saved.Headers)
	return out
}

// SetCustomParams is the inverse of CustomParams.
func SetCustomParams(saved *storage.ManualRequestState, params []storage.CustomParameter) {
	saved.PathParams, saved.QueryParams, saved.Headers = nil, nil, nil
	for _, p := range params {
		pair := storage.KeyValuePair{ID: p.ID, Key: p.Name, Value: p.Value, Enabled: p.Enabled}
		switch p.In {
		case "path":
			saved.PathParams = append(saved.PathParams, pair)
		case "header":
			saved.Headers = append(saved.Headers, pair)
		default:
			saved.QueryParams = append(saved.QueryParams, pair)
		}
	}
}

// Result is what came out of a request.
type Result struct {
	Name     string
	Response *request.Response
	Curl     string
	// Set and Unset are changes to make to the environment called EnvName,
	// or to the collection if there is none.
	EnvName      string
	CollectionID string
	Set          map[string]string
	Unset        []string
	Console      []string
	Tests        []Test
	// ScriptError is why the post-response script stopped early.
	ScriptError string
	History     storage.HistoryEntry
}

// Failed reports whether the request, a script or a test went wrong. Without
// tests an error status counts as a failure too.
func (r Result) Failed() bool {
	if r.Response.Error != "" || r.ScriptError != "" {
		return true
	}
	if len(r.Tests) == 0 {
		return r.Response.Status >= 400
	}
	return slices.ContainsFunc(r.Tests, func(t Test) bool { return t.Error != "" })
}

// ApplyEnvironment stores the result's variable changes.
func (r Result) ApplyEnvironment(store *storage.Store) error {
	if len(r.Set) == 0 && len(r.Unset) == 0 {
		return nil
	}
	return StoreVariables(store, r.EnvName, r.CollectionID, r.Set, r.Unset)
}

// MergeVariables returns the variables that apply in a collection: its own
// win over the environment's, which are shared by all.
func MergeVariables(env, own map[string]string) map[string]string {
	out := map[string]string{}
	maps.Copy(out, env)
	maps.Copy(out, own)
	return out
}

// StoreVariables stores variables where they take effect: in the collection
// if it has them already, else in the environment called envName or, if that
// is empty, in the collection. Removed ones are removed from both.
func StoreVariables(store *storage.Store, envName, collectionID string, set map[string]string, unset []string) error {
	var own map[string]string
	isCollection := false
	if c := store.Collection(collectionID); c != nil {
		own = c.Variables
		// A spec on its own isn't shown as a collection.
		isCollection = collectionID != "" || len(store.LoadSavedRequests().Collections) > 1
	}
	inCollection, inEnvironment := map[string]string{}, map[string]string{}
	for key, value := range set {
		_, has := own[key]
		if has || (envName == "" && isCollection) {
			inCollection[key] = value
		} else {
			inEnvironment[key] = value
		}
	}
	isOwn := func(key string) bool { _, ok := own[key]; return ok }
	if len(inCollection) > 0 || slices.ContainsFunc(unset, isOwn) {
		if err := store.UpdateCollectionVariables(collectionID, inCollection, unset); err != nil {
			return err
		}
	}
	if len(inEnvironment) == 0 && (len(unset) == 0 || envName == "") {
		return nil
	}
	err := storage.ErrNotFound
	if store != nil && envName != "" {
		err = store.UpdateEnvironment(envName, inEnvironment, unset)
	}
	if errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("no active environment to store %s in", strings.Join(slices.Sorted(maps.Keys(inEnvironment)), ", "))
	}
	return err
}

// Run executes req. Failures are part of the result.
func Run(ctx context.Context, client request.HTTPClient, env Environment, req Request) Result {
	result := Result{Name: req.Name, EnvName: env.Name}
	var own map[string]string
	if req.Collection != nil {
		result.CollectionID = req.Collection.ID
		own = req.Collection.Variables
	}
	vars := newVariables(MergeVariables(env.Vars, own))
	req.Global.baseURL = ResolveBaseURL(req.Global.Servers, req.Global.Server, MergeVariables(env.Vars, req.Global.Variables))
	result.History = storage.HistoryEntry{ManualRequestState: req.asManual()}

	result.Response, result.Curl = result.send(ctx, client, env, req, vars)

	if result.Response.Error == "" {
		result.capture(req.Captures, vars)
		if req.PostScript != "" {
			sent := draft{Method: result.Response.RequestMethod, URL: result.Response.RequestURL, Headers: []draftHeader{}, Body: result.Response.RequestBody}
			for _, name := range slices.Sorted(maps.Keys(result.Response.RequestHeaders)) {
				sent.Headers = append(sent.Headers, draftHeader{name, result.Response.RequestHeaders[name]})
			}
			if _, err := result.runScript(ctx, "post-response script", req.PostScript, sent, vars, env.Name, result.Response); err != nil {
				result.ScriptError = request.Printable(err.Error())
			}
		}
	}

	result.Set = vars.set
	result.Unset = slices.Sorted(maps.Keys(vars.unset))
	result.History.URL = result.Response.RequestURL
	result.History.Status = result.Response.Status
	result.History.TimeMs = result.Response.TimeMs
	result.History.Error = result.Response.Error
	return result
}

func (r *Result) send(ctx context.Context, client request.HTTPClient, env Environment, req Request, vars *variables) (*request.Response, string) {
	fail := func(err error) (*request.Response, string) {
		return &request.Response{StatusText: "Error", Error: request.Printable(err.Error()), RequestMethod: strings.ToUpper(req.Method)}, ""
	}
	if client == nil {
		return fail(errors.New("no HTTP client configured"))
	}
	if req.PreScript != "" {
		before := req.draft()
		after, err := r.runScript(ctx, "pre-request script", req.PreScript, before, vars, env.Name, nil)
		if err == nil {
			err = req.apply(before, after)
		}
		if err != nil {
			return fail(err)
		}
	}
	spec, schemes, err := r.build(req, vars.all())
	if err != nil {
		return fail(err)
	}
	// What a collection defines stays there, to apply when it is run again.
	if len(schemes) > 0 && r.History.Auth == nil && (req.Collection == nil || req.Collection.Auth == nil) {
		r.History.Auth = &storage.RequestAuth{Type: storage.AuthSchemes, Schemes: schemes}
	}
	return request.Execute(request.WithContext(ctx, client), spec)
}

func (req *Request) collector(envVars map[string]string) *request.ParameterCollector {
	return &request.ParameterCollector{
		SpecParams: req.SpecParams, CustomParams: req.CustomParams,
		DisabledParams: req.Disabled, ParameterValues: req.ParamValues, EnvVars: envVars,
	}
}

// draft is the request before interpolation, as a pre-request script sees
// it.
func (req *Request) draft() draft {
	d := draft{Method: strings.ToUpper(req.Method), URL: req.Path, Headers: []draftHeader{}, Body: req.Body}
	for _, h := range req.collector(nil).HeaderParams() {
		d.Headers = append(d.Headers, draftHeader{h.Key, h.Value})
	}
	return d
}

// apply takes over what a script changed.
func (req *Request) apply(before, after draft) error {
	req.Method, req.Path = after.Method, after.URL
	if after.Body != before.Body {
		// Importing a collection must not hand it the user's files.
		known := request.FileRefs(req.ContentType, before.Body)
		for _, path := range request.FileRefs(req.ContentType, after.Body) {
			if !slices.Contains(known, path) {
				return fmt.Errorf("pre-request script: a script can't attach the file %s", path)
			}
		}
		req.Body = after.Body
	}
	if slices.Equal(before.Headers, after.Headers) {
		return nil
	}
	isHeader := func(in string) bool { return in == "header" }
	req.SpecParams = slices.DeleteFunc(slices.Clone(req.SpecParams), func(p openapi.Parameter) bool { return isHeader(p.In) })
	req.CustomParams = slices.DeleteFunc(slices.Clone(req.CustomParams), func(p storage.CustomParameter) bool { return isHeader(p.In) })
	for _, h := range after.Headers {
		req.CustomParams = append(req.CustomParams, storage.CustomParameter{Name: h.Key, Value: h.Value, In: "header", Enabled: true})
	}
	return nil
}

var unresolvedRe = regexp.MustCompile(`\{\{([^{}]+)\}\}`)

// ownScheme is the name a request's own credentials are registered under.
const ownScheme = "\x00request"

// build resolves every {{reference}} and returns the request to send, plus
// the spec security schemes whose stored credentials it carries.
func (r *Result) build(req Request, envVars map[string]string) (request.Spec, []string, error) {
	collector := req.collector(envVars)
	path := collector.ApplyPathParams(req.Path)
	base := ResolveBaseURL(req.Servers, req.Server, envVars)
	if err := request.CheckFake(base + path); err != nil {
		return request.Spec{}, nil, err
	}
	if missing := unresolvedRe.FindStringSubmatch(base + path); missing != nil {
		return request.Spec{}, nil, fmt.Errorf("variable %q in the URL is set neither in the collection nor in the active environment", missing[1])
	}
	// WireEncode comes after interpolation: before it the body is still the
	// text the user edits, in which {{references}} are recognizable.
	body, err := request.InterpolateBody(req.ContentType, req.Body, envVars)
	if err != nil {
		return request.Spec{}, nil, err
	}

	spec := request.Spec{
		Method:       req.Method,
		BaseURL:      base,
		Path:         path,
		QueryParams:  collector.QueryParams(),
		HeaderParams: collector.HeaderParams(),
		CookieParams: collector.CookieParams(),
		Body:         bodyformat.WireEncode(req.ContentType, body),
		ContentType:  req.ContentType,
		Accept:       req.Accept,
		Problems:     collector.Problems(),
	}

	// Nobody wants to send these as text.
	err = request.CheckFake(body)
	for _, params := range [][]storage.KeyValuePair{spec.QueryParams, spec.HeaderParams, spec.CookieParams} {
		for _, p := range params {
			err = cmp.Or(err, request.CheckFake(p.Value))
		}
	}
	if err != nil {
		return request.Spec{}, nil, err
	}

	auth := req.Auth
	if auth == nil && req.Collection != nil && !req.Public {
		auth = req.Collection.Auth
	}
	if auth != nil && auth.Type != storage.AuthSchemes {
		spec.OperationSecurity, spec.SecuritySchemes, spec.AuthCredentials = ownAuth(*auth, envVars)
		return spec, nil, nil
	}
	withheld := req.resolveSchemes(&spec, auth != nil, envVars)
	if auth != nil {
		requirement := openapi.SecurityRequirement{}
		for _, name := range auth.Schemes {
			requirement[name] = nil
		}
		spec.OperationSecurity = []openapi.SecurityRequirement{requirement}
	} else {
		spec.OperationSecurity = req.Security
	}
	for _, name := range request.ChosenSchemes(spec) {
		if host := withheld[name]; host != "" {
			r.log("The credential for " + name + " is not sent to " + host + ". Set the request's or its collection's own auth if it needs any.")
		}
	}
	if auth != nil && len(request.ChosenSchemes(spec)) == 0 {
		r.log("Sent without auth: no credential is set for " + strings.Join(auth.Schemes, " + "))
	}
	for name := range withheld {
		delete(spec.AuthCredentials, name)
	}
	return spec, request.ChosenSchemes(spec), nil
}

// resolveSchemes fills in the security schemes a request can use and their
// credentials. An absolute URL may point anywhere, and so may a collection's
// servers, so credentials are meant for the server of the spec they were
// entered for. Those that must not be sent are returned with the host.
// Schemes chosen by name are sent wherever the request goes.
func (req *Request) resolveSchemes(spec *request.Spec, chosen bool, envVars map[string]string) map[string]string {
	withheld := map[string]string{}
	spec.SecuritySchemes = map[string]openapi.SecurityScheme{}
	spec.AuthCredentials = map[string]string{}
	add := func(name string, scheme openapi.SecurityScheme, credential, home string, chosen bool) {
		spec.SecuritySchemes[name] = scheme
		if credential == "" {
			return
		}
		spec.AuthCredentials[name] = request.Interpolate(credential, envVars)
		if host, other := OtherHost(home, spec.BaseURL, spec.Path); other && !chosen {
			withheld[name] = host
		}
	}
	first := req.Collection == nil || req.Collection.ID == ""
	own := first || req.Collection.Spec != ""
	if own {
		for name, scheme := range req.Schemes {
			add(name, scheme, req.Credentials[name], spec.BaseURL, chosen)
		}
	}
	if first {
		return withheld
	}
	for name, scheme := range req.Global.Schemes {
		declared, ok := spec.SecuritySchemes[name]
		switch {
		case !ok:
			add(name, scheme, req.Global.Credentials[name], req.Global.baseURL, chosen)
		// The collection's own scheme of that name is what was meant, so this
		// is no choice to send the first API's credential elsewhere.
		case req.Credentials[name] == "" && SameScheme(declared, scheme):
			add(name, scheme, req.Global.Credentials[name], req.Global.baseURL, false)
		}
	}
	return withheld
}

// OtherHost reports whether a request leaves the server at home, and for
// where. path is relative to base, or a URL of its own.
func OtherHost(home, base, path string) (string, bool) {
	target, err := url.Parse(strings.TrimPrefix(path, "/"))
	if err != nil || target.Host == "" {
		if home == base {
			return "", false
		}
		if target, err = url.Parse(base); err != nil {
			return base, true
		}
	}
	server, err := url.Parse(home)
	return target.Host, err != nil || server.Host != target.Host || server.Scheme != target.Scheme
}

func ownAuth(auth storage.RequestAuth, envVars map[string]string) ([]openapi.SecurityRequirement, map[string]openapi.SecurityScheme, map[string]string) {
	scheme := openapi.SecurityScheme{Type: "http", Scheme: auth.Type}
	switch auth.Type {
	case storage.AuthBearer, storage.AuthBasic:
	case storage.AuthAPIKey:
		scheme = openapi.SecurityScheme{Type: "apiKey", Name: request.Interpolate(auth.Name, envVars), In: auth.In}
		if scheme.In == "" {
			scheme.In = "header"
		}
	default:
		return nil, nil, nil
	}
	return []openapi.SecurityRequirement{{ownScheme: nil}},
		map[string]openapi.SecurityScheme{ownScheme: scheme},
		map[string]string{ownScheme: request.Interpolate(auth.Value, envVars)}
}

// asManual describes the request for the history: as entered, with spec
// parameters turned into plain rows.
func (req *Request) asManual() storage.ManualRequestState {
	out := storage.ManualRequestState{
		Method: strings.ToUpper(req.Method), Path: req.Path, Body: req.Body, ContentType: req.ContentType, Auth: req.Auth, CollectionID: req.CollectionID, Extras: req.Extras,
	}
	params := slices.Clone(req.CustomParams)
	var cookies []string
	for _, p := range req.SpecParams {
		value := req.ParamValues[p.Name]
		if value == "" {
			value = request.ValueText(p.DefaultValue())
		}
		if value == "" || slices.Contains(req.Disabled, p.Name) {
			continue
		}
		if p.In == "cookie" {
			cookies = append(cookies, p.Name+"="+value)
			continue
		}
		params = append(params, storage.CustomParameter{ID: uuid.NewString(), Name: p.Name, Value: value, In: p.In, Enabled: true})
	}
	if len(cookies) > 0 {
		params = append(params, storage.CustomParameter{ID: uuid.NewString(), Name: "Cookie", Value: strings.Join(cookies, "; "), In: "header", Enabled: true})
	}
	SetCustomParams(&out, params)
	return out
}

// capture copies response values into variables.
func (r *Result) capture(captures []storage.Capture, vars *variables) {
	for _, c := range captures {
		value, err := Extract(r.Response, c.Path)
		if err != nil {
			r.log(fmt.Sprintf("%s not captured from %s: %v", c.Variable, c.Path, err))
			continue
		}
		vars.setEnv(c.Variable, value)
		r.log(c.Variable + " captured from " + c.Path) // the value may be a secret
	}
}

// Extract reads the value a capture path points at.
func Extract(resp *request.Response, path string) (string, error) {
	value, err := jsonpath.Get(resp.Raw, path)
	if err != nil {
		return "", err
	}
	return jsonpath.Text(value), nil
}

// ResolveBaseURL is the URL requests go to: the selected server with its
// {variables} and {{env}} references filled in. A server without a host of
// its own (a relative URL in a spec loaded from disk, or no servers at all)
// is placed under the environment's baseUrl.
func ResolveBaseURL(servers []openapi.Server, selected int, envVars map[string]string) string {
	base := ""
	if len(servers) > 0 {
		if selected < 0 || selected >= len(servers) {
			selected = 0
		}
		base = request.Interpolate(servers[selected].ResolvedURL(envVars), envVars)
	}
	if strings.Contains(base, "://") {
		return base
	}
	if host := request.Interpolate(envVars[request.BaseURLVariable], envVars); host != "" {
		return strings.TrimRight(host, "/") + "/" + strings.TrimLeft(base, "/")
	}
	if len(servers) == 0 {
		return "http://localhost"
	}
	return base
}
