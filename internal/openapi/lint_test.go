package openapi

import (
	"slices"
	"strings"
	"testing"
)

func TestLint(t *testing.T) {
	spec, err := Parse([]byte(`
openapi: 3.0.3
info: {title: T}
security: [{ghost: []}]
paths:
  /a/{id}:
    get:
      operationId: same
      x-owner: core
      x-limits: {rps: 5}
      parameters: [{name: other, in: path, required: true, schema: {type: string}}]
      responses: {'200': {description: ok}}
  /b:
    get: {operationId: same}
`), "spec.yaml")
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(spec.Problems, "\n")
	for _, want := range []string{
		"info: version is missing",
		`security: security scheme "ghost" is not defined`,
		`GET /a/{id}: path parameter "other" is not in the path`,
		`GET /a/{id}: path parameter "id" is not declared`,
		"GET /b: no responses are documented",
		`GET /b: operationId "same" is already used by GET /a/{id}`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	want := []Extension{{"x-owner", "core"}, {"x-limits", `{"rps":5}`}}
	if got := spec.Endpoints[0].Operation.Extensions; !slices.Equal(got, want) {
		t.Errorf("extensions %v", got)
	}
}

func TestBrokenRefIsAProblemNotAFailure(t *testing.T) {
	spec, err := Parse([]byte(`
openapi: 3.0.3
info: {title: T, version: '1'}
paths:
  /a:
    get:
      responses:
        '200':
          description: ok
          content: {application/json: {schema: {$ref: '#/components/schemas/Missing'}}}
  /b:
    get: {responses: {'200': {description: ok}}}
`), "spec.yaml")
	if err != nil {
		t.Fatalf("one broken $ref made the whole spec unusable: %v", err)
	}
	if len(spec.Endpoints) != 2 || len(spec.Problems) == 0 {
		t.Errorf("%d endpoints, problems %v", len(spec.Endpoints), spec.Problems)
	}
}

func TestParseRejectsOtherDocuments(t *testing.T) {
	for _, text := range []string{"<!doctype html><html><body>Sign in</body></html>", `{"a":1}`, "", "just text"} {
		if _, err := Parse([]byte(text), "https://example.com/x"); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestMinimalParsesCleanly(t *testing.T) {
	spec, err := Parse(Minimal("My \"API\"", "1.0", "https://example.com"), "x.json")
	if err != nil || len(spec.Problems) > 0 || spec.Spec.Info.Title != `My "API"` {
		t.Errorf("%+v, %v", spec, err)
	}
}
