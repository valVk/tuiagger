// Package openapi holds a plain, resolved representation of an OpenAPI 3.x
// spec (no $ref, no ordered-map indirection) so later phases can render and
// walk it without touching libopenapi's model types directly.
package openapi

// HTTPMethod is a lowercase OpenAPI operation verb.
type HTTPMethod string

const (
	MethodGet     HTTPMethod = "get"
	MethodPost    HTTPMethod = "post"
	MethodPut     HTTPMethod = "put"
	MethodDelete  HTTPMethod = "delete"
	MethodPatch   HTTPMethod = "patch"
	MethodOptions HTTPMethod = "options"
	MethodHead    HTTPMethod = "head"
	MethodTrace   HTTPMethod = "trace"
	MethodQuery   HTTPMethod = "query" // OpenAPI 3.2
)

// HTTPMethods lists verbs in the fixed order operations are extracted in.
var HTTPMethods = []HTTPMethod{
	MethodGet, MethodPost, MethodPut, MethodDelete,
	MethodPatch, MethodOptions, MethodHead, MethodTrace, MethodQuery,
}

type Spec struct {
	OpenAPI    string
	Info       Info
	Servers    []Server
	Paths      []PathEntry
	Components *Components
	Tags       []Tag
	Security   []SecurityRequirement
	// Webhooks are requests the API makes to its consumer: documented, but
	// never executable from here.
	Webhooks     []PathEntry
	ExternalDocs *ExternalDocs
}

// EffectiveSecurity is what an operation with the given requirements asks
// for: its own, else the spec's. Many specs describe their schemes but never
// say which operations need one. Then each scheme is an alternative, so that
// a credential the user has set is sent. An empty list still means "none".
func (s *Spec) EffectiveSecurity(own []SecurityRequirement) []SecurityRequirement {
	switch {
	case own != nil:
		return own
	case s.Security != nil || s.Components == nil:
		return s.Security
	}
	var out []SecurityRequirement
	for _, name := range s.Components.SecuritySchemeOrder {
		// mutualTLS needs no credential and would always win.
		if s.Components.SecuritySchemes[name].Type != "mutualTLS" {
			out = append(out, SecurityRequirement{name: nil})
		}
	}
	return out
}

// ExternalDocs links to documentation hosted outside the spec.
type ExternalDocs struct {
	URL         string
	Description string
}

// SecurityRequirement maps a security scheme name to its required scopes
// (empty for non-OAuth2 schemes), matching one entry of OpenAPI's
// `security: [{ schemeName: [...scopes] }]` array.
type SecurityRequirement map[string][]string

// PathEntry preserves spec declaration order (a Go map would not).
type PathEntry struct {
	Path string
	Item PathItem
}

type Info struct {
	Title          string
	Version        string
	Summary        string
	Description    string
	TermsOfService string
	ContactName    string
	ContactURL     string
	ContactEmail   string
	LicenseName    string
	LicenseURL     string
}

type Server struct {
	URL         string
	Description string
	Variables   []ServerVariable
}

// ServerVariable is one {name} placeholder in a Server's URL.
type ServerVariable struct {
	Name        string
	Default     string
	Enum        []string
	Description string
}

type PathItem struct {
	Summary     string
	Description string
	Operations  map[HTTPMethod]*Operation
	// ExtraMethods lists OpenAPI 3.2 additionalOperations keys in
	// declaration order; their operations live in Operations too.
	ExtraMethods []HTTPMethod
}

type Operation struct {
	Tags        []string
	Summary     string
	Description string
	OperationID string
	Parameters  []Parameter
	RequestBody *RequestBody
	Responses   []ResponseEntry
	Deprecated  bool
	// Security is nil when the operation declares nothing (the spec-level
	// requirement applies) and empty but non-nil for `security: []`, which
	// explicitly makes the operation public.
	Security []SecurityRequirement
	// Servers overrides the spec-level list when non-empty. Path-level
	// servers are already folded in.
	Servers      []Server
	ExternalDocs *ExternalDocs
	// Callbacks names the callbacks this operation may trigger, as
	// "name: METHOD expression".
	Callbacks []string
	// Extensions are the operation's x-* fields.
	Extensions []Extension
}

// Extension is one vendor-specific field, its value as compact JSON.
type Extension struct {
	Name  string
	Value string
}

type ResponseEntry struct {
	Status   string
	Response Response
}

type Parameter struct {
	Name        string
	In          string // path | query | header | cookie
	Required    bool
	Description string
	Deprecated  bool
	Example     any
	Examples    []NamedExample
	Schema      *Schema
	// Style/Explode are resolved to the OpenAPI defaults for In when the
	// spec leaves them out.
	Style         string
	Explode       bool
	AllowReserved bool
	// ContentType is set when the parameter is described by `content`
	// instead of `schema`; its value is sent as one pre-serialized string.
	ContentType string
}

// DefaultValue is the value sent when the user hasn't entered one: the
// schema default, or an example if the parameter is required. An optional
// parameter's example is only a hint, so it isn't returned here.
func (p Parameter) DefaultValue() any {
	if p.Schema != nil && p.Schema.Default != nil {
		return p.Schema.Default
	}
	if p.Required {
		return p.ExampleValue()
	}
	return nil
}

// ExampleValue is the first example available for the parameter.
func (p Parameter) ExampleValue() any {
	switch {
	case p.Example != nil:
		return p.Example
	case len(p.Examples) > 0:
		return p.Examples[0].Value
	case p.Schema != nil:
		return p.Schema.Example
	}
	return nil
}

// NamedExample is one entry of an `examples` map.
type NamedExample struct {
	Name    string
	Summary string
	Value   any
}

type RequestBody struct {
	Description string
	Required    bool
	Content     map[string]MediaType
}

type MediaType struct {
	Schema   *Schema
	Example  any
	Examples []NamedExample
}

// AllExamples lists the media type's own examples, the unnamed `example`
// first.
func (mt MediaType) AllExamples() []NamedExample {
	if mt.Example == nil {
		return mt.Examples
	}
	return append([]NamedExample{{Name: "example", Value: mt.Example}}, mt.Examples...)
}

type Response struct {
	Description string
	Content     map[string]MediaType
	Headers     []ResponseHeader
	// Links describes follow-up operations as "name -> operationId".
	Links []string
}

// ResponseHeader is one documented response header.
type ResponseHeader struct {
	Name        string
	Description string
	Schema      *Schema
}

// Property preserves schema property declaration order.
type Property struct {
	Name   string
	Schema *Schema
}

type Schema struct {
	// Type holds one or more JSON Schema types. OpenAPI 3.0 has exactly one
	// (or none); 3.1 allows an array (e.g. ["string", "null"]).
	Type        []string
	Format      string
	Title       string
	Description string
	Default     any
	Enum        []any
	Items       *Schema
	Properties  []Property
	Required    []string
	Nullable    bool
	Example     any

	// Name is the component name this schema was referenced by, if any.
	Name    string
	XMLName string
	Const   any

	// AllOf/OneOf/AnyOf are kept as declared. Use Flatten to get a schema
	// with the unambiguous parts merged.
	AllOf []*Schema
	OneOf []*Schema
	AnyOf []*Schema

	// AdditionalProperties is the value schema of a free-form map.
	AdditionalProperties *Schema

	Minimum          *float64
	Maximum          *float64
	ExclusiveMinimum bool
	ExclusiveMaximum bool
	MultipleOf       *float64
	MinLength        *int64
	MaxLength        *int64
	MinItems         *int64
	MaxItems         *int64
	Pattern          string
	ContentMediaType string
	ReadOnly         bool
	WriteOnly        bool
	Deprecated       bool

	// Circular is set on the placeholder standing in for a $ref that is
	// still being converted; it points at the real schema.
	Circular *Schema
}

type Components struct {
	Schemas map[string]*Schema
	// SchemaOrder preserves declaration order, see SecuritySchemeOrder.
	SchemaOrder     []string
	SecuritySchemes map[string]SecurityScheme
	// SecuritySchemeOrder preserves the spec's original declaration order
	// (a plain Go map has none) — matches InfoPopup.tsx's
	// `Object.entries(spec.components.securitySchemes)`, which iterates in
	// the source JS object's insertion order, not alphabetically.
	SecuritySchemeOrder []string
}

type SecurityScheme struct {
	Type         string
	Description  string
	Name         string
	In           string
	Scheme       string
	BearerFormat string
	Flows        []OAuthFlow
	// OpenIDConnectURL is the discovery document of an openIdConnect scheme.
	OpenIDConnectURL string
}

// OAuth2 grant names as spelled in an OpenAPI `flows` object.
const (
	FlowAuthorizationCode = "authorizationCode"
	FlowClientCredentials = "clientCredentials"
	FlowPassword          = "password"
	FlowImplicit          = "implicit"
)

// OAuthFlow is one grant an oauth2 security scheme supports.
type OAuthFlow struct {
	Type             string
	AuthorizationURL string
	TokenURL         string
	Scopes           []string
}

type Tag struct {
	Name        string
	Description string
}
