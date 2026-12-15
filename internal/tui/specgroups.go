package tui

import (
	"slices"

	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

// specGroup is one of the project's specs, as the info popup lists them.
type specGroup struct {
	ID     string // of the collection
	Title  string
	Spec   *openapi.ParsedSpec
	Server int
	// Auth replaces what is configured for the spec's schemes, if set.
	Auth *storage.RequestAuth
}

// specGroups lists the specs of all collections.
func (m Model) specGroups() []specGroup {
	var groups []specGroup
	for _, c := range m.Collections {
		if spec := m.Specs[c.ID].ParsedSpec; spec != nil {
			groups = append(groups, specGroup{c.ID, c.Name, spec, c.Server, c.Auth})
		}
	}
	if len(groups) == 0 {
		groups = []specGroup{{Title: m.Spec.Spec.Info.Title, Spec: m.Spec}}
	}
	return groups
}

// serverRow is a server of one of the specs.
type serverRow struct {
	openapi.Server
	ID     string // of the collection
	Index  int    // within its spec
	Active bool
	// Heading is the spec's title on its first row, if there are several.
	Heading string
}

func (m Model) serverRows() []serverRow {
	var rows []serverRow
	groups := m.specGroups()
	for _, g := range groups {
		servers := g.Spec.Spec.Servers
		if len(servers) == 0 {
			servers = []openapi.Server{{URL: "http://localhost", Description: "Default"}}
		}
		for i, server := range servers {
			row := serverRow{Server: server, ID: g.ID, Index: i, Active: i == g.Server}
			if i == 0 && len(groups) > 1 {
				row.Heading = g.Title
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// selectServer makes a row's server the active one of its spec.
func (m Model) selectServer(row serverRow) Model {
	if row.ID == "" && m.CollectionName == "" {
		// Not stored: the next spec opened from here may be another one.
		m.Collections = slices.Clone(m.Collections)
		m.collection("").Server = row.Index
		return m
	}
	err := m.Store.UpdateCollection(row.ID, func(c *storage.Collection) { c.Server = row.Index })
	return m.refreshSavedRequests().reportSave(err)
}

// authRow is a security scheme of one of the specs.
type authRow struct {
	ID     string // of the collection
	Name   string
	Scheme openapi.SecurityScheme
	// Note says what applies while no credential is set.
	Note    string
	Heading string
	// Label names the scheme in messages.
	Label string
}

// key is what the scheme's credential is stored under.
func (r authRow) key() string { return storage.CollectionPath(r.ID, r.Name) }

func (m Model) authRows() []authRow {
	var rows []authRow
	groups := m.specGroups()
	for _, g := range groups {
		for i, name := range authSchemeNames(g.Spec) {
			row := authRow{ID: g.ID, Name: name, Label: name, Scheme: g.Spec.Spec.Components.SecuritySchemes[name], Note: m.credentialNote(g.ID, name)}
			if len(groups) > 1 {
				row.Label += " of " + g.Title
				if i == 0 {
					row.Heading = g.Title
					if g.Auth != nil {
						row.Heading += "  (replaced by its own auth: " + describeRequestAuth(g.Auth) + ")"
					}
				}
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func (m Model) authRow(key string) (authRow, bool) {
	rows := m.authRows()
	if i := slices.IndexFunc(rows, func(r authRow) bool { return r.key() == key }); i >= 0 {
		return rows[i], true
	}
	return authRow{}, false
}

// credentialNote describes where the credential for a scheme comes from,
// the way runner.Run chooses it.
func (m Model) credentialNote(id, name string) string {
	if c := m.collection(id); c == nil || c.Spec == "" {
		id = ""
	}
	if runner.Credentials(m.Store, id)[name] != "" {
		return "set"
	}
	if id == "" || runner.Credentials(m.Store, "")[name] == "" || m.Spec.Spec.Components == nil {
		return "not set"
	}
	first, ok := m.Spec.Spec.Components.SecuritySchemes[name]
	spec, _ := m.specOf(id)
	if !ok || spec.Spec.Components == nil || !runner.SameScheme(first, spec.Spec.Components.SecuritySchemes[name]) {
		return "not set"
	}
	home := m.collection("")
	if home == nil {
		return "not set"
	}
	if host, other := runner.OtherHost(m.baseURL(""), m.baseURL(id), ""); other {
		return "not set; the one of " + home.Name + " is not sent to " + host
	}
	return "same as " + home.Name
}

// schemesFor lists the schemes a request in a collection can choose: its
// spec's, then those of the first one.
func (m Model) schemesFor(id string) []string {
	spec, _ := m.specOf(id)
	names := slices.Clone(authSchemeNames(spec))
	for _, name := range authSchemeNames(m.Spec) {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// specProblems lists the problems of all specs.
func (m Model) specProblems() []string {
	groups := m.specGroups()
	var out []string
	for _, g := range groups {
		for _, problem := range g.Spec.Problems {
			if len(groups) > 1 {
				problem = g.Title + ": " + problem
			}
			out = append(out, request.Printable(problem))
		}
	}
	return out
}
