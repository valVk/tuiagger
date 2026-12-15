package postman

import (
	"strings"
	"testing"

	"github.com/valVK/tuiagger/internal/bodyformat"
	"github.com/valVK/tuiagger/internal/storage"
)

const collection = `{
  "info": {"name": "Shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "auth": {"type": "bearer", "bearer": [{"key": "token", "value": "{{token}}", "type": "string"}]},
  "event": [{"listen": "prerequest", "script": {"exec": ["const a = 1;"]}}],
  "variable": [{"key": "baseUrl", "value": "https://shop.example.com"}, {"key": "n", "value": 5}, {"key": "off", "value": "x", "disabled": true}],
  "item": [
    {"name": "Orders", "item": [
      {"name": "EU", "auth": {"type": "basic", "basic": {"username": "u", "password": "p"}}, "item": [
        {"name": "Get order", "event": [{"listen": "prerequest", "script": {"exec": "const a = 2;"}}, {"listen": "test", "script": {"exec": ["pm.test('x', () => {});", ""]}}],
         "request": {"method": "GET", "header": [{"key": "X-A", "value": "1"}, {"key": "X-B", "value": "2", "disabled": true}],
           "url": {"raw": "{{baseUrl}}/orders/:id/lines?full=true&x=1", "query": [{"key": "full", "value": "true"}, {"key": "x", "value": "1", "disabled": true}], "variable": [{"key": "id", "value": "42"}]}}}
      ]}
    ]},
    {"name": "Upload", "request": {"method": "POST", "auth": {"type": "noauth"}, "header": [{"key": "Content-Type", "value": "multipart/form-data"}],
      "url": "localhost:8080/upload", "body": {"mode": "formdata", "formdata": [{"key": "f", "type": "file", "src": "/etc/passwd"}, {"key": "t", "value": "@/etc/passwd", "type": "text"}]}}},
    {"name": "Login", "request": {"method": "POST", "url": "{{baseUrl}}/login", "body": {"mode": "urlencoded", "urlencoded": [{"key": "a", "value": "1 2"}, {"key": "b", "value": "x", "disabled": true}]}}},
    {"name": "Text", "request": {"method": "PUT", "auth": {"type": "hawk"}, "url": "{{baseUrl}}/t", "body": {"mode": "raw", "raw": "hi", "options": {"raw": {"language": "text"}}}}},
    {"name": "Graph", "request": {"method": "POST", "url": "{{baseUrl}}/g", "body": {"mode": "graphql", "graphql": {"query": "{ a }", "variables": "{\"x\": 1}"}}}},
    {"name": "Short", "request": "https://example.com/a?b=c"}
  ]
}`

func TestParseCollection(t *testing.T) {
	if Detect([]byte(collection)) != CollectionFile || Detect([]byte(`{"collection":`+collection+`}`)) != CollectionFile {
		t.Error("collection not recognized")
	}
	c, err := ParseCollection([]byte(collection))
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Shop" || len(c.Requests) != 6 || len(c.Variables) != 2 || c.Variables["n"] != "5" {
		t.Fatalf("got %+v", c)
	}
	order := c.Requests[0]
	if order.Tag != "Orders / EU" || order.Path != "{{baseUrl}}/orders/{id}/lines" {
		t.Errorf("order %s in %s", order.Path, order.Tag)
	}
	if len(order.PathParams) != 1 || order.PathParams[0].Value != "42" || len(order.QueryParams) != 2 || order.QueryParams[1].Enabled || order.Headers[1].Enabled {
		t.Errorf("parameters %+v %+v %+v", order.PathParams, order.QueryParams, order.Headers)
	}
	if order.Auth.Type != storage.AuthBasic || order.Auth.Value != "u:p" {
		t.Errorf("folder auth %+v", order.Auth)
	}
	if strings.Count(order.PreScript, "(function () {") != 2 || order.PostScript != "pm.test('x', () => {});" {
		t.Errorf("scripts %q / %q", order.PreScript, order.PostScript)
	}
	upload := c.Requests[1]
	if upload.Tag != "default" || upload.Path != "http://localhost:8080/upload" || upload.Auth.Type != storage.AuthNone || len(upload.Headers) != 0 {
		t.Errorf("upload %+v", upload)
	}
	if upload.ContentType != bodyformat.Multipart || upload.Body != "f=@path/to/file\nt=\\@/etc/passwd" {
		t.Errorf("a collection must not choose files to upload: %q", upload.Body)
	}
	if login := c.Requests[2]; login.Body != "a=1 2" || login.Auth.Value != "{{token}}" || login.Auth.Type != storage.AuthBearer {
		t.Errorf("login %+v %+v", login, login.Auth)
	}
	if plain := c.Requests[3]; plain.Auth != nil || len(plain.Headers) != 1 || plain.Headers[0].Value != "text/plain" {
		t.Errorf("text %+v", plain)
	}
	if graph := c.Requests[4]; !strings.Contains(graph.Body, `"x": 1`) || !strings.Contains(graph.Body, `"query": "{ a }"`) {
		t.Errorf("graphql %q", graph.Body)
	}
	if short := c.Requests[5]; short.Method != "GET" || short.Path != "https://example.com/a" || short.QueryParams[0].Value != "c" {
		t.Errorf("short %+v", short)
	}
	if c.Scripts != 6 || len(c.Warnings) != 2 {
		t.Errorf("%d scripts, warnings %q", c.Scripts, c.Warnings)
	}

	store, _ := storage.NewStore(t.TempDir(), t.TempDir())
	for _, want := range []int{6, 0} { // importing again adds nothing
		if added, err := c.Merge(store); added != want || err != nil {
			t.Errorf("added %d, %v; want %d", added, err, want)
		}
	}
	envs := store.LoadEnvironments()
	if len(envs.Environments) != 1 || envs.ActiveIndex != 0 || len(store.LoadSavedRequests().CustomTags) != 1 {
		t.Errorf("environments %+v", envs)
	}
}

func TestParseEnvironment(t *testing.T) {
	data := []byte(`{"id":"1","name":"prod","values":[{"key":"a","value":"1","enabled":true},{"key":"b","value":"2","enabled":false}],"_postman_variable_scope":"environment"}`)
	if Detect(data) != EnvironmentFile {
		t.Error("environment not recognized")
	}
	env, err := ParseEnvironment(data)
	if err != nil || env.Name != "prod" || len(env.Variables) != 1 {
		t.Errorf("got %+v, %v", env, err)
	}
	for _, other := range []string{`{"openapi":"3.0.0","info":{"title":"x"},"paths":{}}`, "openapi: 3.0.0", "<html>", "[]"} {
		if Detect([]byte(other)) != NotPostman {
			t.Errorf("%s taken for a Postman file", other)
		}
	}
}
