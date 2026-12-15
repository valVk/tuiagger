package openapi

import (
	"encoding/json"
	"strings"

	"github.com/pb33f/libopenapi/datamodel/high/base"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/pb33f/libopenapi/orderedmap"
	yaml "go.yaml.in/yaml/v4"
)

// converter turns libopenapi's model into this package's plain types. Each
// $ref'd schema is converted once and then shared, so the result is a graph
// rather than a tree: expanding every use separately grows exponentially on
// specs that lean on oneOf/anyOf.
type converter struct {
	schemas map[string]*Schema
	pending map[*Schema]bool
}

func convertDocument(doc *v3.Document) *Spec {
	c := &converter{schemas: map[string]*Schema{}, pending: map[*Schema]bool{}}
	spec := &Spec{
		OpenAPI:      doc.Version,
		Info:         convertInfo(doc.Info),
		Servers:      convertServers(doc.Servers),
		ExternalDocs: convertExternalDocs(doc.ExternalDocs),
	}

	for _, t := range doc.Tags {
		spec.Tags = append(spec.Tags, Tag{Name: t.Name, Description: t.Description})
	}

	spec.Security = convertSecurity(doc.Security)

	if doc.Paths != nil {
		for path, item := range doc.Paths.PathItems.FromOldest() {
			spec.Paths = append(spec.Paths, PathEntry{Path: path, Item: c.pathItem(item)})
		}
	}
	if doc.Webhooks != nil {
		for name, item := range doc.Webhooks.FromOldest() {
			spec.Webhooks = append(spec.Webhooks, PathEntry{Path: name, Item: c.pathItem(item)})
		}
	}

	if doc.Components != nil {
		spec.Components = c.components(doc.Components)
	}

	return spec
}

func convertInfo(info *base.Info) Info {
	if info == nil {
		return Info{}
	}
	out := Info{
		Title:          info.Title,
		Version:        info.Version,
		Summary:        info.Summary,
		Description:    info.Description,
		TermsOfService: info.TermsOfService,
	}
	if info.Contact != nil {
		out.ContactName, out.ContactURL, out.ContactEmail = info.Contact.Name, info.Contact.URL, info.Contact.Email
	}
	if info.License != nil {
		out.LicenseName, out.LicenseURL = info.License.Name, info.License.URL
	}
	return out
}

func convertExternalDocs(d *base.ExternalDoc) *ExternalDocs {
	if d == nil || d.URL == "" {
		return nil
	}
	return &ExternalDocs{URL: d.URL, Description: d.Description}
}

func convertServers(servers []*v3.Server) []Server {
	var out []Server
	for _, s := range servers {
		server := Server{URL: s.URL, Description: s.Description}
		if s.Variables != nil {
			for name, v := range s.Variables.FromOldest() {
				server.Variables = append(server.Variables, ServerVariable{
					Name: name, Default: v.Default, Enum: v.Enum, Description: v.Description,
				})
			}
		}
		out = append(out, server)
	}
	return out
}

func (c *converter) pathItem(item *v3.PathItem) PathItem {
	pi := PathItem{
		Summary:     item.Summary,
		Description: item.Description,
		Operations:  make(map[HTTPMethod]*Operation),
	}
	shared := c.parameters(item.Parameters)
	servers := convertServers(item.Servers)
	add := func(method HTTPMethod, op *v3.Operation) {
		if op == nil {
			return
		}
		converted := c.operation(op)
		converted.Parameters = mergeParameters(shared, converted.Parameters)
		if len(converted.Servers) == 0 {
			converted.Servers = servers
		}
		pi.Operations[method] = converted
	}
	add(MethodGet, item.Get)
	add(MethodPost, item.Post)
	add(MethodPut, item.Put)
	add(MethodDelete, item.Delete)
	add(MethodPatch, item.Patch)
	add(MethodOptions, item.Options)
	add(MethodHead, item.Head)
	add(MethodTrace, item.Trace)
	add(MethodQuery, item.Query)
	// Read from the low-level model: libopenapi 0.38 parses
	// additionalOperations but never copies them to the high-level PathItem.
	if low := item.GoLow(); low != nil && low.AdditionalOperations.Value != nil {
		for name, op := range low.AdditionalOperations.Value.FromOldest() {
			method := HTTPMethod(name.Value)
			if op.Value == nil || pi.Operations[method] != nil {
				continue
			}
			add(method, v3.NewOperation(op.Value))
			pi.ExtraMethods = append(pi.ExtraMethods, method)
		}
	}
	return pi
}

// mergeParameters applies the OpenAPI rule that path-level parameters are
// shared by every operation, and an operation overrides one by redeclaring
// the same name and location.
func mergeParameters(shared, own []Parameter) []Parameter {
	if len(shared) == 0 {
		return own
	}
	overridden := make(map[[2]string]bool, len(own))
	for _, p := range own {
		overridden[[2]string{p.In, p.Name}] = true
	}
	out := make([]Parameter, 0, len(shared)+len(own))
	for _, p := range shared {
		if !overridden[[2]string{p.In, p.Name}] {
			out = append(out, p)
		}
	}
	return append(out, own...)
}

func (c *converter) operation(op *v3.Operation) *Operation {
	out := &Operation{
		Tags:         op.Tags,
		Summary:      op.Summary,
		Description:  op.Description,
		OperationID:  op.OperationId,
		Deprecated:   op.Deprecated != nil && *op.Deprecated,
		Security:     convertSecurity(op.Security),
		Servers:      convertServers(op.Servers),
		Parameters:   c.parameters(op.Parameters),
		ExternalDocs: convertExternalDocs(op.ExternalDocs),
	}

	if op.Extensions != nil {
		for name, node := range op.Extensions.FromOldest() {
			out.Extensions = append(out.Extensions, Extension{Name: name, Value: extensionText(node)})
		}
	}

	if op.RequestBody != nil {
		out.RequestBody = &RequestBody{
			Description: op.RequestBody.Description,
			Required:    op.RequestBody.Required != nil && *op.RequestBody.Required,
			Content:     c.mediaTypes(op.RequestBody.Content),
		}
	}

	if op.Responses != nil {
		if op.Responses.Codes != nil {
			for status, resp := range op.Responses.Codes.FromOldest() {
				out.Responses = append(out.Responses, ResponseEntry{Status: status, Response: c.response(resp)})
			}
		}
		if op.Responses.Default != nil {
			out.Responses = append(out.Responses, ResponseEntry{Status: "default", Response: c.response(op.Responses.Default)})
		}
	}

	if op.Callbacks != nil {
		for name, cb := range op.Callbacks.FromOldest() {
			if cb == nil || cb.Expression == nil {
				continue
			}
			for expr, item := range cb.Expression.FromOldest() {
				for _, method := range c.pathItem(item).methods() {
					out.Callbacks = append(out.Callbacks, name+": "+strings.ToUpper(string(method))+" "+expr)
				}
			}
		}
	}

	return out
}

func (c *converter) response(resp *v3.Response) Response {
	out := Response{Description: resp.Description, Content: c.mediaTypes(resp.Content)}
	if resp.Headers != nil {
		for name, h := range resp.Headers.FromOldest() {
			out.Headers = append(out.Headers, ResponseHeader{
				Name: name, Description: h.Description, Schema: c.schemaProxy(h.Schema),
			})
		}
	}
	if resp.Links != nil {
		for name, l := range resp.Links.FromOldest() {
			target := l.OperationId
			if target == "" {
				target = l.OperationRef
			}
			out.Links = append(out.Links, name+" -> "+target)
		}
	}
	return out
}

func (c *converter) parameters(params []*v3.Parameter) []Parameter {
	var out []Parameter
	for _, p := range params {
		out = append(out, c.parameter(p))
	}
	return out
}

func (c *converter) parameter(p *v3.Parameter) Parameter {
	out := Parameter{
		Name:          p.Name,
		In:            p.In,
		Required:      p.Required != nil && *p.Required,
		Description:   p.Description,
		Deprecated:    p.Deprecated,
		Example:       nodeToAny(p.Example),
		Examples:      convertExamples(p.Examples),
		Schema:        Flatten(c.schemaProxy(p.Schema)),
		Style:         p.Style,
		AllowReserved: p.AllowReserved,
	}
	if p.Schema == nil && p.Content != nil {
		for contentType, mt := range p.Content.FromOldest() {
			out.ContentType = contentType
			out.Schema = Flatten(c.schemaProxy(mt.Schema))
			if out.Example == nil {
				out.Example = nodeToAny(mt.Example)
			}
			break // the spec allows exactly one entry
		}
	}
	if out.Style == "" {
		out.Style = "simple"
		if p.In == "query" || p.In == "cookie" {
			out.Style = "form"
		}
	}
	out.Explode = out.Style == "form"
	if p.Explode != nil {
		out.Explode = *p.Explode
	}
	return out
}

func (c *converter) mediaTypes(content *orderedmap.Map[string, *v3.MediaType]) map[string]MediaType {
	if content == nil {
		return nil
	}
	out := make(map[string]MediaType)
	for k, mt := range content.FromOldest() {
		out[k] = MediaType{
			Schema:   c.schemaProxy(mt.Schema),
			Example:  nodeToAny(mt.Example),
			Examples: convertExamples(mt.Examples),
		}
	}
	return out
}

func convertExamples(examples *orderedmap.Map[string, *base.Example]) []NamedExample {
	if examples == nil {
		return nil
	}
	var out []NamedExample
	for name, e := range examples.FromOldest() {
		value := nodeToAny(e.Value)
		if value == nil {
			value = nodeToAny(e.DataValue)
		}
		if value == nil {
			continue // externalValue: nothing to show without fetching it
		}
		out = append(out, NamedExample{Name: name, Summary: e.Summary, Value: value})
	}
	return out
}

func extensionText(node *yaml.Node) string {
	if node == nil {
		return ""
	}
	if node.Kind == yaml.ScalarNode {
		return node.Value
	}
	var value any
	if err := node.Decode(&value); err != nil {
		return ""
	}
	text, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(text)
}

// convertSecurity keeps nil (not declared) distinct from empty (declared as
// `security: []`) — see Operation.Security.
func convertSecurity(reqs []*base.SecurityRequirement) []SecurityRequirement {
	if reqs == nil {
		return nil
	}
	out := []SecurityRequirement{}
	for _, r := range reqs {
		req := SecurityRequirement{}
		if r.Requirements != nil {
			for name, scopes := range r.Requirements.FromOldest() {
				req[name] = scopes
			}
		}
		out = append(out, req)
	}
	return out
}

func (c *converter) components(comps *v3.Components) *Components {
	out := &Components{
		Schemas:         make(map[string]*Schema),
		SecuritySchemes: make(map[string]SecurityScheme),
	}
	if comps.Schemas != nil {
		for name, proxy := range comps.Schemas.FromOldest() {
			s := c.schemaProxy(proxy)
			if s != nil && s.Name == "" {
				s.Name = name
			}
			out.Schemas[name] = s
			out.SchemaOrder = append(out.SchemaOrder, name)
		}
	}
	if comps.SecuritySchemes != nil {
		for name, ss := range comps.SecuritySchemes.FromOldest() {
			out.SecuritySchemes[name] = SecurityScheme{
				Type:             ss.Type,
				Description:      ss.Description,
				Name:             ss.Name,
				In:               ss.In,
				Scheme:           ss.Scheme,
				BearerFormat:     ss.BearerFormat,
				Flows:            convertFlows(ss.Flows),
				OpenIDConnectURL: ss.OpenIdConnectUrl,
			}
			out.SecuritySchemeOrder = append(out.SecuritySchemeOrder, name)
		}
	}
	return out
}

func convertFlows(flows *v3.OAuthFlows) []OAuthFlow {
	if flows == nil {
		return nil
	}
	var out []OAuthFlow
	add := func(name string, f *v3.OAuthFlow) {
		if f == nil {
			return
		}
		flow := OAuthFlow{Type: name, AuthorizationURL: f.AuthorizationUrl, TokenURL: f.TokenUrl}
		if f.Scopes != nil {
			for scope := range f.Scopes.FromOldest() {
				flow.Scopes = append(flow.Scopes, scope)
			}
		}
		out = append(out, flow)
	}
	add(FlowAuthorizationCode, flows.AuthorizationCode)
	add(FlowClientCredentials, flows.ClientCredentials)
	add(FlowPassword, flows.Password)
	add(FlowImplicit, flows.Implicit)
	return out
}

// schemaProxy converts a schema, reusing the result for a $ref seen before.
// A $ref that is still being converted yields a placeholder whose Circular
// field points at the schema in progress.
func (c *converter) schemaProxy(proxy *base.SchemaProxy) *Schema {
	if proxy == nil {
		return nil
	}

	if !proxy.IsReference() {
		s := proxy.Schema()
		if s == nil {
			return nil
		}
		out := &Schema{}
		c.fillSchema(out, s)
		return out
	}

	ref := proxy.GetReference()
	key := ref
	if origin := proxy.GetReferenceOrigin(); origin != nil {
		key = origin.AbsoluteLocation + "|" + ref
	}
	if known, ok := c.schemas[key]; ok {
		if c.pending[known] {
			return &Schema{Description: "(circular reference)", Name: known.Name, Circular: known}
		}
		return known
	}
	s := proxy.Schema()
	if s == nil {
		return nil
	}
	out := &Schema{Name: ref[strings.LastIndex(ref, "/")+1:]}
	c.schemas[key] = out
	c.pending[out] = true
	c.fillSchema(out, s)
	delete(c.pending, out)
	return out
}

func (c *converter) schemaList(proxies []*base.SchemaProxy) []*Schema {
	var out []*Schema
	for _, p := range proxies {
		if s := c.schemaProxy(p); s != nil {
			out = append(out, s)
		}
	}
	return out
}

func isTrue(b *bool) bool { return b != nil && *b }

func (c *converter) fillSchema(out *Schema, s *base.Schema) {
	out.Type = s.Type
	out.Format = s.Format
	out.Title = s.Title
	out.Description = s.Description
	out.Required = s.Required
	out.Nullable = isTrue(s.Nullable)
	out.Default = nodeToAny(s.Default)
	out.Example = nodeToAny(s.Example)
	out.Const = nodeToAny(s.Const)
	out.Minimum, out.Maximum, out.MultipleOf = s.Minimum, s.Maximum, s.MultipleOf
	out.MinLength, out.MaxLength = s.MinLength, s.MaxLength
	out.MinItems, out.MaxItems = s.MinItems, s.MaxItems
	out.Pattern = s.Pattern
	out.ContentMediaType = s.ContentMediaType
	out.ReadOnly, out.WriteOnly = isTrue(s.ReadOnly), isTrue(s.WriteOnly)
	out.Deprecated = isTrue(s.Deprecated)
	if out.Example == nil && len(s.Examples) > 0 {
		out.Example = nodeToAny(s.Examples[0])
	}
	if s.XML != nil {
		out.XMLName = s.XML.Name
	}

	// 3.0 spells exclusivity as a flag on minimum/maximum, 3.1 as a bound of
	// its own.
	if e := s.ExclusiveMinimum; e != nil {
		if e.IsA() {
			out.ExclusiveMinimum = e.A
		} else {
			out.Minimum, out.ExclusiveMinimum = &e.B, true
		}
	}
	if e := s.ExclusiveMaximum; e != nil {
		if e.IsA() {
			out.ExclusiveMaximum = e.A
		} else {
			out.Maximum, out.ExclusiveMaximum = &e.B, true
		}
	}

	for _, n := range s.Enum {
		out.Enum = append(out.Enum, nodeToAny(n))
	}

	out.AllOf = c.schemaList(s.AllOf)
	out.OneOf = c.schemaList(s.OneOf)
	out.AnyOf = c.schemaList(s.AnyOf)

	if s.Items != nil && s.Items.IsA() {
		out.Items = c.schemaProxy(s.Items.A)
	}

	if ap := s.AdditionalProperties; ap != nil {
		switch {
		case ap.IsA():
			out.AdditionalProperties = c.schemaProxy(ap.A)
		case ap.B:
			out.AdditionalProperties = &Schema{}
		}
	}

	if s.Properties != nil {
		for name, propProxy := range s.Properties.FromOldest() {
			out.Properties = append(out.Properties, Property{Name: name, Schema: c.schemaProxy(propProxy)})
		}
	}
}

func nodeToAny(node *yaml.Node) any {
	if node == nil {
		return nil
	}
	var v any
	if err := node.Decode(&v); err != nil {
		return nil
	}
	return v
}
