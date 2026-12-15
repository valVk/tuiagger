package openapi

import (
	"bytes"
	"fmt"
	"net/url"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v4"
)

func isSwagger2(data []byte) bool {
	if !bytes.Contains(data, []byte("swagger")) {
		return false // skip a second full parse for the common case
	}
	var head struct {
		Swagger string `yaml:"swagger"`
	}
	return yaml.Unmarshal(data, &head) == nil && strings.HasPrefix(head.Swagger, "2.")
}

// convertSwagger2 rewrites a Swagger 2.0 document as OpenAPI 3.0 so the rest
// of the app only deals with one model. It works on YAML nodes rather than
// maps to keep declaration order, which the UI displays.
func convertSwagger2(data []byte, source string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("document is not an object")
	}
	c := &swagger2Converter{root: doc.Content[0]}
	out := c.document(source)
	rewriteRefs(out)
	return yaml.Marshal(out)
}

type swagger2Converter struct{ root *yaml.Node }

// --- small yaml.Node helpers ---

func get(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func str(n *yaml.Node, key string) string {
	if v := get(n, key); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

func list(n *yaml.Node) []*yaml.Node {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	return n.Content
}

func strList(n *yaml.Node) []string {
	var out []string
	for _, item := range list(n) {
		out = append(out, item.Value)
	}
	return out
}

func scalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func boolean(v bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: fmt.Sprint(v)}
}

func mapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }

func sequence(items ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: items}
}

// put appends key: value, dropping nil values so absent input stays absent.
func put(n *yaml.Node, key string, value *yaml.Node) {
	if value != nil {
		n.Content = append(n.Content, scalar(key), value)
	}
}

func copyKeys(dst, src *yaml.Node, keys ...string) {
	for _, k := range keys {
		put(dst, k, get(src, k))
	}
}

// each visits a mapping's entries in order.
func each(n *yaml.Node, visit func(key string, value *yaml.Node)) {
	if n == nil || n.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		visit(n.Content[i].Value, n.Content[i+1])
	}
}

// --- conversion ---

func (c *swagger2Converter) document(source string) *yaml.Node {
	out := mapping()
	put(out, "openapi", scalar("3.0.3"))
	copyKeys(out, c.root, "info", "tags", "externalDocs", "security")
	put(out, "servers", c.servers(source))

	paths := mapping()
	each(get(c.root, "paths"), func(path string, item *yaml.Node) {
		put(paths, path, c.pathItem(item))
	})
	put(out, "paths", paths)

	components := mapping()
	put(components, "schemas", get(c.root, "definitions"))
	responses := mapping()
	each(get(c.root, "responses"), func(name string, r *yaml.Node) {
		put(responses, name, c.response(r, strList(get(c.root, "produces"))))
	})
	put(components, "responses", responses)
	schemes := mapping()
	each(get(c.root, "securityDefinitions"), func(name string, s *yaml.Node) {
		put(schemes, name, securityScheme(s))
	})
	put(components, "securitySchemes", schemes)
	put(out, "components", components)
	return out
}

// servers combines schemes, host and basePath. Anything missing comes from
// where the document was fetched, as the 2.0 spec says.
func (c *swagger2Converter) servers(source string) *yaml.Node {
	host, basePath := str(c.root, "host"), str(c.root, "basePath")
	schemes := strList(get(c.root, "schemes"))
	if host == "" {
		if basePath == "" {
			basePath = "/"
		}
		server := mapping()
		put(server, "url", scalar(basePath))
		return sequence(server)
	}
	if len(schemes) == 0 {
		schemes = []string{"https"}
		if u, err := url.Parse(source); err == nil && isRemote(source) {
			schemes = []string{u.Scheme}
		}
	}
	out := sequence()
	for _, scheme := range schemes {
		server := mapping()
		put(server, "url", scalar(scheme+"://"+host+basePath))
		out.Content = append(out.Content, server)
	}
	return out
}

func (c *swagger2Converter) pathItem(item *yaml.Node) *yaml.Node {
	out := mapping()
	// Path-level body/formData parameters have no 3.0 equivalent, so shared
	// parameters are pushed down into each operation.
	shared := c.resolveParameters(get(item, "parameters"))
	each(item, func(key string, value *yaml.Node) {
		switch key {
		case "get", "put", "post", "delete", "options", "head", "patch":
			put(out, key, c.operation(value, shared))
		case "parameters":
		default:
			put(out, key, value)
		}
	})
	return out
}

func (c *swagger2Converter) resolveParameters(params *yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for _, p := range list(params) {
		if name, ok := strings.CutPrefix(str(p, "$ref"), "#/parameters/"); ok {
			p = get(get(c.root, "parameters"), name)
		}
		if p != nil {
			out = append(out, p)
		}
	}
	return out
}

func (c *swagger2Converter) operation(op *yaml.Node, shared []*yaml.Node) *yaml.Node {
	out := mapping()
	copyKeys(out, op, "tags", "summary", "description", "externalDocs", "operationId", "deprecated", "security")

	consumes, produces := strList(get(op, "consumes")), strList(get(op, "produces"))
	if get(op, "consumes") == nil {
		consumes = strList(get(c.root, "consumes"))
	}
	if get(op, "produces") == nil {
		produces = strList(get(c.root, "produces"))
	}

	own := c.resolveParameters(get(op, "parameters"))
	all := slices.Clone(own)
	for _, p := range shared {
		if !slices.ContainsFunc(own, func(o *yaml.Node) bool {
			return str(o, "name") == str(p, "name") && str(o, "in") == str(p, "in")
		}) {
			all = append(all, p)
		}
	}

	params, form := sequence(), []*yaml.Node{}
	for _, p := range all {
		switch str(p, "in") {
		case "body":
			put(out, "requestBody", bodyParameter(p, consumes))
		case "formData":
			form = append(form, p)
		default:
			params.Content = append(params.Content, parameter(p))
		}
	}
	if len(form) > 0 {
		put(out, "requestBody", formBody(form, consumes))
	}
	put(out, "parameters", params)

	responses := mapping()
	each(get(op, "responses"), func(status string, r *yaml.Node) {
		put(responses, status, c.response(r, produces))
	})
	put(out, "responses", responses)
	return out
}

func content(types []string, schema *yaml.Node) *yaml.Node {
	if len(types) == 0 {
		types = []string{"application/json"}
	}
	out := mapping()
	for _, t := range types {
		mt := mapping()
		put(mt, "schema", schema)
		put(out, t, mt)
	}
	return out
}

func bodyParameter(p *yaml.Node, consumes []string) *yaml.Node {
	out := mapping()
	copyKeys(out, p, "description", "required")
	put(out, "content", content(consumes, get(p, "schema")))
	return out
}

func formBody(params []*yaml.Node, consumes []string) *yaml.Node {
	properties, required, hasFile := mapping(), sequence(), false
	for _, p := range params {
		schema := inlineSchema(p)
		put(schema, "description", get(p, "description"))
		if str(p, "type") == "file" {
			hasFile = true
		}
		put(properties, str(p, "name"), schema)
		if str(p, "required") == "true" {
			required.Content = append(required.Content, scalar(str(p, "name")))
		}
	}
	schema := mapping()
	put(schema, "type", scalar("object"))
	put(schema, "properties", properties)
	if len(required.Content) > 0 {
		put(schema, "required", required)
	}

	var types []string
	for _, t := range consumes {
		if t == "multipart/form-data" || (t == "application/x-www-form-urlencoded" && !hasFile) {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		types = []string{"application/x-www-form-urlencoded"}
		if hasFile {
			types = []string{"multipart/form-data"}
		}
	}
	out := mapping()
	put(out, "content", content(types, schema))
	return out
}

// inlineSchema collects the type keywords 2.0 puts directly on parameters,
// headers and items.
func inlineSchema(p *yaml.Node) *yaml.Node {
	out := mapping()
	if str(p, "type") == "file" {
		put(out, "type", scalar("string"))
		put(out, "format", scalar("binary"))
		return out
	}
	copyKeys(out, p, "type", "format", "default", "enum", "maximum", "exclusiveMaximum", "minimum",
		"exclusiveMinimum", "maxLength", "minLength", "pattern", "maxItems", "minItems", "uniqueItems", "multipleOf")
	if items := get(p, "items"); items != nil {
		put(out, "items", inlineSchema(items))
	}
	return out
}

func parameter(p *yaml.Node) *yaml.Node {
	if get(p, "$ref") != nil {
		return p
	}
	out := mapping()
	copyKeys(out, p, "name", "in", "description", "required")
	put(out, "schema", inlineSchema(p))
	if str(p, "type") == "array" {
		style, explode := "", false
		switch str(p, "collectionFormat") {
		case "multi":
			explode = true
		case "ssv":
			style = "spaceDelimited"
		case "pipes":
			style = "pipeDelimited"
		}
		if style != "" && str(p, "in") == "query" {
			put(out, "style", scalar(style))
		}
		put(out, "explode", boolean(explode))
	}
	return out
}

func (c *swagger2Converter) response(r *yaml.Node, produces []string) *yaml.Node {
	if get(r, "$ref") != nil {
		return r
	}
	out := mapping()
	put(out, "description", scalar(str(r, "description")))
	headers := mapping()
	each(get(r, "headers"), func(name string, h *yaml.Node) {
		header := mapping()
		copyKeys(header, h, "description")
		put(header, "schema", inlineSchema(h))
		put(headers, name, header)
	})
	if len(headers.Content) > 0 {
		put(out, "headers", headers)
	}
	if schema := get(r, "schema"); schema != nil {
		body := content(produces, schema)
		each(get(r, "examples"), func(contentType string, example *yaml.Node) {
			if mt := get(body, contentType); mt != nil {
				put(mt, "example", example)
			}
		})
		put(out, "content", body)
	}
	return out
}

func securityScheme(s *yaml.Node) *yaml.Node {
	out := mapping()
	switch str(s, "type") {
	case "basic":
		put(out, "type", scalar("http"))
		put(out, "scheme", scalar("basic"))
		copyKeys(out, s, "description")
	case "oauth2":
		put(out, "type", scalar("oauth2"))
		copyKeys(out, s, "description")
		flow := mapping()
		copyKeys(flow, s, "authorizationUrl", "tokenUrl")
		scopes := get(s, "scopes")
		if scopes == nil {
			scopes = mapping()
		}
		put(flow, "scopes", scopes)
		name := str(s, "flow")
		switch name {
		case "accessCode":
			name = FlowAuthorizationCode
		case "application":
			name = FlowClientCredentials
		}
		flows := mapping()
		put(flows, name, flow)
		put(out, "flows", flows)
	default:
		return s
	}
	return out
}

var refPrefixes = strings.NewReplacer(
	"#/definitions/", "#/components/schemas/",
	"#/responses/", "#/components/responses/",
)

// rewriteRefs updates $ref targets to their 3.0 locations. Schemas are
// shared between content types, so nodes may be visited more than once; the
// replacement is idempotent.
func rewriteRefs(n *yaml.Node) {
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "$ref" && n.Content[i+1].Kind == yaml.ScalarNode {
				n.Content[i+1].Value = refPrefixes.Replace(n.Content[i+1].Value)
			}
		}
	}
	for _, child := range n.Content {
		rewriteRefs(child)
	}
}
