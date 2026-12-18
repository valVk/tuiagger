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
	ID    string // of the collection
	Title string
	Spec  *openapi.ParsedSpec
	// Config has the selected server and those the user added.
	Config *storage.Collection
	// Auth replaces what is configured for the spec's schemes, if set.
	Auth *storage.RequestAuth
}

// specGroups lists the specs of all collections.
func (m Model) specGroups() []specGroup {
	var groups []specGroup
	for _, c := range m.Collections {
		if spec := m.Specs[c.ID].ParsedSpec; spec != nil {
			groups = append(groups, specGroup{c.ID, c.Name, spec, &c, c.Auth})
		}
	}
	if len(groups) == 0 {
		groups = []specGroup{{Title: m.Spec.Spec.Info.Title, Spec: m.Spec, Config: &storage.Collection{}}}
	}
	return groups
}

// serverRow is a server of one of the specs.
type serverRow struct {
	openapi.Server
	ID     string // of the collection
	Index  int    // within its spec
	Custom bool   // added by the user
	Active bool
	// Heading is the spec's title on its first row, if there are several.
	Heading string
	// Values are the variables that fill in the URL.
	Values map[string]string
}

func (m Model) serverRows() []serverRow {
	var rows []serverRow
	groups := m.specGroups()
	for _, g := range groups {
		servers := g.Spec.Spec.Servers
		if len(servers) == 0 {
			servers = []openapi.Server{{URL: "http://localhost", Description: "Default"}}
		}
		values := m.variables(g.ID)
		for i, server := range servers {
			row := serverRow{Server: server, ID: g.ID, Index: i, Active: i == g.Config.Server && g.Config.CustomServer == "", Values: values}
			if i == 0 && len(groups) > 1 {
				row.Heading = g.Title
			}
			rows = append(rows, row)
		}
		for _, url := range g.Config.Servers {
			server := openapi.Server{URL: url, Description: "added by you"}
			rows = append(rows, serverRow{Server: server, ID: g.ID, Custom: true, Active: url == g.Config.CustomServer, Values: values})
		}
	}
	return rows
}

// selectServer makes a row's server the active one of its spec.
func (m Model) selectServer(row serverRow) Model {
	m, err := m.changeServers(row.ID, func(c *storage.Collection) {
		c.CustomServer = ""
		if row.Custom {
			c.CustomServer = row.URL
		} else {
			c.Server = row.Index
		}
	})
	if err != nil {
		m.Info.Servers.Status = err.Error()
	}
	return m
}

// changeServers changes a collection's selected or added servers.
func (m Model) changeServers(id string, change func(*storage.Collection)) (Model, error) {
	if id == "" && m.CollectionName == "" {
		// Not stored: the next spec opened from here may be another one.
		m.Collections = slices.Clone(m.Collections)
		if c := m.collection(""); c != nil {
			change(c)
		}
		return m, nil
	}
	err := m.Store.UpdateCollection(id, change)
	return m.refreshSavedRequests(), err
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
