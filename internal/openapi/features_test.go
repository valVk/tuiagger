package openapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func parseText(t *testing.T, text string) *ParsedSpec {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spec.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseOpenAPISpec(path)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

const header = "openapi: 3.0.3\ninfo: {title: T, version: '1'}\n"

func TestPathLevelParametersAreMergedAndOverridable(t *testing.T) {
	p := parseText(t, header+`
paths:
  /a/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: string}}
      - {name: q, in: query, description: shared, schema: {type: string}}
    get:
      parameters: [{name: q, in: query, description: own, schema: {type: integer}}]
      responses: {'200': {description: ok}}
`)
	params := p.Endpoints[0].Operation.Parameters
	if len(params) != 2 || params[0].Name != "id" || params[1].Description != "own" {
		t.Errorf("unexpected parameters: %+v", params)
	}
}

func TestEmptySecurityIsDistinctFromUndeclared(t *testing.T) {
	p := parseText(t, header+`
security: [{k: []}]
paths:
  /public: {get: {security: [], responses: {'200': {description: ok}}}}
  /default: {get: {responses: {'200': {description: ok}}}}
components: {securitySchemes: {k: {type: http, scheme: bearer}}}
`)
	if s := p.Endpoints[0].Operation.Security; s == nil || len(s) != 0 {
		t.Errorf("expected declared-empty security, got %#v", s)
	}
	if s := p.Endpoints[1].Operation.Security; s != nil {
		t.Errorf("expected undeclared security to be nil, got %#v", s)
	}
}

func TestRelativeServersResolveAgainstSpecURL(t *testing.T) {
	spec := header + `
servers: [{url: /api/v3}, {url: v1}, {url: ../up}, {url: 'https://{r}.x.io', variables: {r: {default: eu, enum: [eu, us]}}}]
paths:
  /a:
    servers: [{url: /own}]
    get: {responses: {'200': {description: ok}}}
`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(spec)) }))
	defer srv.Close()
	p, err := ParseOpenAPISpec(srv.URL + "/docs/spec.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{srv.URL + "/api/v3", srv.URL + "/docs/v1", srv.URL + "/up", "https://{r}.x.io"} {
		if got := p.Spec.Servers[i].URL; got != want {
			t.Errorf("server %d: got %q, want %q", i, got, want)
		}
	}
	if got := p.Endpoints[0].Operation.Servers[0].URL; got != srv.URL+"/own" {
		t.Errorf("path-level server: got %q", got)
	}
	s := p.Spec.Servers[3]
	for value, want := range map[string]string{"": "https://eu.x.io", "us": "https://us.x.io", "unlisted": "https://unlisted.x.io"} {
		if got := s.ResolvedURL(map[string]string{"r": value}); got != want {
			t.Errorf("r=%q: got %q, want %q", value, got, want)
		}
	}
}

func TestComposedSchemas(t *testing.T) {
	p := parseText(t, header+`
paths: {}
components:
  schemas:
    Pet:
      type: object
      required: [name]
      discriminator: {propertyName: name}
      oneOf: [{$ref: '#/components/schemas/Dog'}]
      properties:
        id: {type: integer, readOnly: true}
        name: {type: string, minLength: 3, maxLength: 5, description: Its name}
    Dog:
      allOf:
        - $ref: '#/components/schemas/Pet'
        - {type: object, properties: {bark: {type: boolean}}}
    Map: {type: object, additionalProperties: {type: string}}
    Either: {oneOf: [{type: string}, {type: integer}]}
    Maybe: {anyOf: [{type: integer, minimum: 5, maximum: 6}, {type: 'null'}]}
`)
	schemas := p.Spec.Components.Schemas

	dog := FormatSchema(schemas["Dog"], 0)
	for _, want := range []string{`"name" *: string <length 3..5>`, "// Its name", `"bark": boolean`, "// read-only"} {
		if !strings.Contains(dog, want) {
			t.Errorf("Dog outline lacks %q:\n%s", want, dog)
		}
	}
	body := ScaffoldFakeBody(schemas["Dog"]).(map[string]any)
	if _, ok := body["bark"]; !ok {
		t.Errorf("allOf member missing from scaffold: %v", body)
	}
	if _, ok := body["id"]; ok {
		t.Errorf("read-only property must not be scaffolded: %v", body)
	}
	if n := len(body["name"].(string)); n < 3 || n > 5 {
		t.Errorf("length bounds ignored: %v", body)
	}
	if got := FormatSchema(schemas["Map"], 0); !strings.Contains(got, "[key: string]: string") {
		t.Errorf("unexpected map outline: %s", got)
	}
	if got := FormatSchema(schemas["Either"], 0); !strings.Contains(got, "oneOf") || !strings.Contains(got, "integer") {
		t.Errorf("unexpected oneOf outline: %s", got)
	}
	if ScaffoldFakeBody(schemas["Either"]) == nil {
		t.Errorf("expected a value for oneOf")
	}
	if n := ScaffoldFakeBody(schemas["Maybe"]).(int); n < 5 || n > 6 {
		t.Errorf("numeric bounds ignored: %d", n)
	}
}

// Every schema here references every other one through anyOf; expanding them
// naively never finishes.
func TestDenselyConnectedSchemasStayBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString(header + "paths: {}\ncomponents:\n  schemas:\n")
	names := strings.Split("ABCDEFGHIJKLMNOP", "")
	for _, n := range names {
		b.WriteString("    " + n + ":\n      type: object\n      properties:\n")
		for _, m := range names {
			b.WriteString("        p" + m + ": {anyOf: [{type: string}, {$ref: '#/components/schemas/" + m + "'}]}\n")
		}
	}
	p := parseText(t, b.String())
	if n := strings.Count(FormatSchema(p.Spec.Components.Schemas["A"], 0), "\n"); n > maxFormatLines+1 {
		t.Errorf("outline has %d lines", n)
	}
	ScaffoldFakeBody(p.Spec.Components.Schemas["A"])
}

func TestExternalFileReferences(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "common.yaml"), []byte("Pet:\n  type: object\n  properties: {n: {type: string}}\n"), 0o600)
	main := filepath.Join(dir, "spec.yaml")
	os.WriteFile(main, []byte(header+`
paths:
  /a: {get: {responses: {'200': {description: ok, content: {application/json: {schema: {$ref: './common.yaml#/Pet'}}}}}}}
`), 0o600)
	p, err := ParseOpenAPISpec(main)
	if err != nil {
		t.Fatal(err)
	}
	s := p.Endpoints[0].Operation.Responses[0].Response.Content["application/json"].Schema
	if s == nil || len(s.Properties) != 1 {
		t.Errorf("external schema not resolved: %+v", s)
	}
}

func TestRemoteSpecCannotReadLocalFiles(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret.yaml")
	os.WriteFile(secret, []byte("type: object\nproperties: {leaked: {type: string}}\n"), 0o600)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/spec.yaml" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(header + "paths:\n  /a: {get: {responses: {'200': {description: ok, content: {application/json: {schema: {$ref: '" + secret + "'}}}}}}}\n"))
	}))
	defer srv.Close()
	p, err := ParseOpenAPISpec(srv.URL + "/spec.yaml")
	if err != nil {
		return
	}
	if len(p.Problems) == 0 {
		t.Error("the unresolved $ref is not reported")
	}
	for _, r := range p.Endpoints[0].Operation.Responses {
		if s := r.Response.Content["application/json"].Schema; s != nil && len(s.Properties) > 0 {
			t.Errorf("remote spec read a local file: %+v", s)
		}
	}
}

func TestOpenAPI32MethodsAndWebhooks(t *testing.T) {
	p := parseText(t, `openapi: 3.2.0
info: {title: T, version: '1'}
paths:
  /s:
    query: {responses: {'200': {description: ok}}}
    additionalOperations: {COPY: {responses: {'200': {description: ok}}}}
webhooks:
  created: {post: {responses: {'200': {description: ok}}}}
`)
	if len(p.Endpoints) != 3 || p.Endpoints[0].Method != MethodQuery || p.Endpoints[1].Method != "COPY" {
		t.Fatalf("unexpected endpoints: %+v", p.Endpoints)
	}
	if w := p.Endpoints[2]; !w.Webhook || w.Tags[0] != WebhooksTag {
		t.Errorf("unexpected webhook: %+v", w)
	}
}

func TestSwagger2Conversion(t *testing.T) {
	p := parseText(t, `swagger: "2.0"
info: {title: Old, version: '1'}
host: api.test
basePath: /v1
schemes: [https]
consumes: [application/json]
produces: [application/json]
parameters:
  Body: {name: b, in: body, required: true, schema: {$ref: '#/definitions/Pet'}}
paths:
  /z:
    post:
      parameters: [{$ref: '#/parameters/Body'}, {name: tags, in: query, type: array, collectionFormat: multi, items: {type: string}}]
      responses: {'200': {description: ok, schema: {$ref: '#/definitions/Pet'}}}
  /a/{id}:
    parameters: [{name: id, in: path, required: true, type: integer}]
    post:
      consumes: [multipart/form-data]
      parameters: [{name: f, in: formData, type: file}]
      responses: {'200': {description: ok}}
definitions:
  Pet: {type: object, properties: {name: {type: string}}}
securityDefinitions:
  basic: {type: basic}
  oauth: {type: oauth2, flow: accessCode, authorizationUrl: 'https://a', tokenUrl: 'https://t', scopes: {r: read}}
`)
	if p.Spec.Servers[0].URL != "https://api.test/v1" {
		t.Errorf("unexpected server: %+v", p.Spec.Servers)
	}
	post := p.Endpoints[0]
	if post.Path != "/z" {
		t.Fatalf("declaration order lost: %+v", p.Endpoints)
	}
	if s := post.Operation.RequestBody.Content["application/json"].Schema; s == nil || len(s.Properties) != 1 {
		t.Errorf("body schema not converted: %+v", s)
	}
	if params := post.Operation.Parameters; len(params) != 1 || !params[0].Explode {
		t.Errorf("unexpected parameters: %+v", params)
	}
	upload := p.Endpoints[1].Operation
	if s := upload.RequestBody.Content["multipart/form-data"].Schema; s == nil || s.Properties[0].Schema.Format != "binary" {
		t.Errorf("file field not converted: %+v", s)
	}
	if len(upload.Parameters) != 1 || upload.Parameters[0].Name != "id" {
		t.Errorf("path-level parameter lost: %+v", upload.Parameters)
	}
	schemes := p.Spec.Components.SecuritySchemes
	if schemes["basic"].Scheme != "basic" || schemes["oauth"].Flows[0].Type != FlowAuthorizationCode {
		t.Errorf("unexpected schemes: %+v", schemes)
	}
}

func TestNamedExamplesParsed(t *testing.T) {
	p := parseText(t, header+`
paths:
  /a:
    post:
      requestBody: {content: {application/json: {examples: {one: {value: {k: 1}}, two: {value: {k: 2}}}}}}
      responses: {'200': {description: ok, headers: {X-Rate: {description: limit, schema: {type: integer}}}}}
`)
	op := p.Endpoints[0].Operation
	examples := op.RequestBody.Content["application/json"].AllExamples()
	if len(examples) != 2 || examples[0].Name != "one" {
		t.Fatalf("unexpected examples: %+v", examples)
	}
	if b, _ := json.Marshal(examples[1].Value); string(b) != `{"k":2}` {
		t.Errorf("unexpected example value %s", b)
	}
	if h := op.Responses[0].Response.Headers; len(h) != 1 || h[0].Name != "X-Rate" {
		t.Errorf("unexpected headers: %+v", h)
	}
}
