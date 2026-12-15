package openapi

import (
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
)

// ParsedEndpoint is one operation extracted from a spec's paths.
type ParsedEndpoint struct {
	Path      string
	Method    HTTPMethod
	Operation *Operation
	Tags      []string
	// Webhook marks a documentation-only entry that can't be executed.
	Webhook bool
}

// WebhooksTag is the pseudo-tag webhooks are listed under.
const WebhooksTag = "webhooks"

type ParsedSpec struct {
	Spec      *Spec
	Endpoints []ParsedEndpoint
	Tags      []string
}

// ParseOpenAPISpec loads a spec from a local file path or an http(s) URL and
// converts it into the plain, resolved Spec representation.
func ParseOpenAPISpec(source string) (*ParsedSpec, error) {
	data, err := loadSource(source)
	if err != nil {
		return nil, err
	}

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
	if buildErr != nil {
		return nil, fmt.Errorf("build model for %s: %w", source, buildErr)
	}

	spec := convertDocument(&model.Model)
	resolveServerURLs(spec, source)
	endpoints := ExtractEndpoints(spec)
	tags := ExtractTags(spec, endpoints)

	return &ParsedSpec{Spec: spec, Endpoints: endpoints, Tags: tags}, nil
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

func loadSource(source string) ([]byte, error) {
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
