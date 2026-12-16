package openapi

import (
	"net/url"
	"strings"
)

// resolveServerURLs makes relative server URLs absolute against the URL the
// spec was fetched from, as OpenAPI requires. A spec with no servers gets
// the implied default "/". Specs loaded from disk have nothing to resolve
// against, so their URLs stay relative.
func resolveServerURLs(spec *Spec, source string) {
	if !isRemote(source) {
		return
	}
	base, err := url.Parse(source)
	if err != nil {
		return
	}
	if len(spec.Servers) == 0 {
		spec.Servers = []Server{{URL: "/"}}
	}
	resolve := func(servers []Server) {
		for i := range servers {
			servers[i].URL = resolveServerURL(base, servers[i].URL)
		}
	}
	resolve(spec.Servers)
	for _, entry := range spec.Paths {
		for _, op := range entry.Item.Operations {
			resolve(op.Servers)
		}
	}
}

// resolveServerURL joins textually instead of via url.ResolveReference,
// which would percent-encode the braces of {variable} placeholders.
func resolveServerURL(base *url.URL, server string) string {
	origin := base.Scheme + "://" + base.Host
	switch {
	case strings.Contains(server, "://"), strings.HasPrefix(server, "{"):
		return server
	case strings.HasPrefix(server, "//"):
		return base.Scheme + ":" + server
	case strings.HasPrefix(server, "/"):
		return origin + server
	}
	segments := base.Path[:strings.LastIndex(base.Path, "/")+1]
	if segments == "" {
		segments = "/"
	}
	for {
		switch {
		case strings.HasPrefix(server, "./"):
			server = server[2:]
			continue
		case server == ".", server == "..":
			server += "/"
			continue
		case strings.HasPrefix(server, "../"):
			server = server[3:]
			trimmed := strings.TrimSuffix(segments, "/")
			segments = trimmed[:strings.LastIndex(trimmed, "/")+1]
			if segments == "" {
				segments = "/"
			}
			continue
		}
		return origin + segments + server
	}
}

// ResolvedURL substitutes {variable} placeholders, preferring values (the
// active environment) over each variable's default, also if
// the spec's enum lacks it: specs rarely list every deployment, and silently
// calling another host than the one asked for is worse.
func (s Server) ResolvedURL(values map[string]string) string {
	out := s.URL
	for _, v := range s.Variables {
		value := v.Default
		if override, ok := values[v.Name]; ok && override != "" {
			value = override
		}
		out = strings.ReplaceAll(out, "{"+v.Name+"}", value)
	}
	return out
}
