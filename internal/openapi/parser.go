package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
)

// ParsedEndpoint is one operation extracted from a spec's paths.
type ParsedEndpoint struct {
	Path      string
	Method    HTTPMethod
	Operation *Operation
	Tags      []string
	// Webhook marks a documentation-only entry that can't be executed.
	Webhook bool
	// CollectionID tells apart the endpoints of several specs that are open
	// together. Parsing leaves it empty.
	CollectionID string
}

// WebhooksTag is the pseudo-tag webhooks are listed under.
const WebhooksTag = "webhooks"

type ParsedSpec struct {
	Spec      *Spec
	Endpoints []ParsedEndpoint
	Tags      []string
	// Problems are mistakes in the spec that didn't keep it from loading.
	Problems []string
}

// ParseOpenAPISpec loads a spec from a local file path or an http(s) URL and
// converts it into the plain, resolved Spec representation.
func ParseOpenAPISpec(source string) (*ParsedSpec, error) {
	data, err := Load(source)
	if err != nil {
		return nil, err
	}
	return Parse(data, source)
}

// Parse converts the spec in data. source is where it came from: relative
// server URLs and $refs are resolved against it.
func Parse(data []byte, source string) (*ParsedSpec, error) {
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		return nil, fmt.Errorf("%s is a web page, not an OpenAPI spec; use the URL of the JSON or YAML file", source)
	}
	var err error
	if isSwagger2(data) {
		if data, err = convertSwagger2(data, source); err != nil {
			return nil, fmt.Errorf("convert Swagger 2.0 spec %s: %w", source, err)
		}
	}

	doc, err := libopenapi.NewDocumentWithConfiguration(data, documentConfig(source, data))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", source, err)
	}

	model, buildErr := doc.BuildV3Model()
	if model == nil {
		return nil, fmt.Errorf("build model for %s: %w", source, buildErr)
	}

	spec, err := convertTolerant(&model.Model, buildErr)
	if err != nil {
		return nil, fmt.Errorf("build model for %s: %w", source, err)
	}
	resolveServerURLs(spec, source)
	endpoints := ExtractEndpoints(spec)
	parsed := &ParsedSpec{Spec: spec, Endpoints: endpoints, Tags: ExtractTags(spec, endpoints)}
	if buildErr == nil {
		parsed.Problems = Lint(spec)
		return parsed, nil
	}
	// The affected parts are missing from spec, so linting it would report
	// them a second time, as something else.
	for line := range strings.SplitSeq(buildErr.Error(), "\n") {
		parsed.Problems = append(parsed.Problems, line)
	}
	return parsed, nil
}

// convertTolerant converts a model that may be incomplete because of
// buildErr. The model's accessors aren't safe in that case, so a failure to
// walk it is reported as buildErr.
func convertTolerant(doc *v3.Document, buildErr error) (spec *Spec, err error) {
	if buildErr != nil {
		defer func() {
			if recover() != nil {
				spec, err = nil, buildErr
			}
		}()
	}
	return convertDocument(doc), nil
}

// Minimal is an OpenAPI document without operations, to hold saved requests
// or to start a spec from.
func Minimal(title, version, server string) []byte {
	doc := struct {
		OpenAPI string              `json:"openapi"`
		Info    map[string]string   `json:"info"`
		Servers []map[string]string `json:"servers,omitempty"`
		Paths   map[string]any      `json:"paths"`
	}{OpenAPI: "3.0.3", Info: map[string]string{"title": title, "version": version}, Paths: map[string]any{}}
	if server != "" {
		doc.Servers = []map[string]string{{"url": server}}
	}
	data, _ := json.MarshalIndent(doc, "", "  ") // plain strings can't fail
	return append(data, '\n')
}

// Empty is a spec without operations.
func Empty(title string) *ParsedSpec {
	spec, err := Parse(Minimal(title, "1.0.0", "http://localhost"), "")
	if err != nil {
		panic(err) // not for lack of valid input
	}
	return spec
}

func isRemote(source string) bool {
	return strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://")
}

// externalRefRe matches a $ref that leaves the current document.
var externalRefRe = regexp.MustCompile(`\$ref["']?\s*:\s*["']?[^#"'\s]`)

// documentConfig allows external $refs only when the document has any, since
// enabling them makes libopenapi index the spec's surroundings. A remote
// spec may never reference local files.
func documentConfig(source string, data []byte) *datamodel.DocumentConfiguration {
	cfg := datamodel.NewDocumentConfiguration()
	// The default logger writes to stdout, i.e. straight over the TUI.
	// Failures still come back as errors.
	cfg.Logger = slog.New(slog.DiscardHandler)
	if !externalRefRe.Match(data) {
		return cfg
	}
	cfg.AllowRemoteReferences = true
	if isRemote(source) {
		if u, err := url.Parse(source); err == nil {
			u.Path = u.Path[:strings.LastIndex(u.Path, "/")+1]
			u.RawQuery, u.Fragment = "", ""
			cfg.BaseURL = u
		}
		return cfg
	}
	if abs, err := filepath.Abs(source); err == nil {
		cfg.BasePath = filepath.Dir(abs)
		cfg.SpecFilePath = abs
		cfg.AllowFileReferences = true
	}
	return cfg
}

// Load reads a spec from a file or an http(s) URL.
func Load(source string) ([]byte, error) {
	if isRemote(source) {
		client := &http.Client{Timeout: 30 * time.Second}
		resp, err := client.Get(source)
		if err != nil {
			return nil, fmt.Errorf("fetch %s: %w", source, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("fetch %s: unexpected status %s", source, resp.Status)
		}
		return io.ReadAll(resp.Body)
	}
	return os.ReadFile(source)
}

// ExtractEndpoints walks Paths in declaration order and, within each path,
// HTTPMethods in a fixed order, matching parser.ts's extractEndpoints.
func ExtractEndpoints(spec *Spec) []ParsedEndpoint {
	var endpoints []ParsedEndpoint
	for _, entry := range spec.Paths {
		for _, method := range entry.Item.methods() {
			op := entry.Item.Operations[method]
			tags := op.Tags
			if len(tags) == 0 {
				tags = []string{"default"}
			}
			endpoints = append(endpoints, ParsedEndpoint{
				Path:      entry.Path,
				Method:    method,
				Operation: op,
				Tags:      tags,
			})
		}
	}
	for _, entry := range spec.Webhooks {
		for _, method := range entry.Item.methods() {
			endpoints = append(endpoints, ParsedEndpoint{
				Path:      entry.Path,
				Method:    method,
				Operation: entry.Item.Operations[method],
				Tags:      []string{WebhooksTag},
				Webhook:   true,
			})
		}
	}
	return endpoints
}

// methods lists the verbs the path item defines, standard ones first.
func (pi PathItem) methods() []HTTPMethod {
	var out []HTTPMethod
	for _, method := range HTTPMethods {
		if pi.Operations[method] != nil {
			out = append(out, method)
		}
	}
	return append(out, pi.ExtraMethods...)
}

// ExtractTags merges spec-declared tags with tags only referenced by
// endpoints, preserving spec declaration order first.
func ExtractTags(spec *Spec, endpoints []ParsedEndpoint) []string {
	seen := make(map[string]bool)
	var allTags []string
	for _, t := range spec.Tags {
		if !seen[t.Name] {
			seen[t.Name] = true
			allTags = append(allTags, t.Name)
		}
	}
	for _, ep := range endpoints {
		for _, tag := range ep.Tags {
			if !seen[tag] {
				seen[tag] = true
				allTags = append(allTags, tag)
			}
		}
	}
	return allTags
}

// GetEndpointsByTag groups endpoints by tag, preserving each tag's endpoint
// order (a single endpoint with multiple tags appears in each tag's slice).
func GetEndpointsByTag(endpoints []ParsedEndpoint) map[string][]ParsedEndpoint {
	byTag := make(map[string][]ParsedEndpoint)
	for _, ep := range endpoints {
		for _, tag := range ep.Tags {
			byTag[tag] = append(byTag[tag], ep)
		}
	}
	return byTag
}
