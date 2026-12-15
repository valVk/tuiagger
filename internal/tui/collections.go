package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/runner"
	"github.com/valVK/tuiagger/internal/storage"
)

type collectionPromptKind int

const (
	promptNewCollection collectionPromptKind = iota
	promptRenameCollection
	promptImport
)

// collectionPromptState is a box with one text field: a collection's name,
// or the files to import.
type collectionPromptState struct {
	Kind         collectionPromptKind
	CollectionID string // the one to rename
	Input        textinput.Model
}

func (m Model) enterCollectionPrompt(kind collectionPromptKind, id, value string) Model {
	if m.Store == nil {
		return m
	}
	input := textinput.New()
	input.Prompt = ""
	input.Width = 52
	input.SetValue(value)
	input.Focus()
	m.CollectionPrompt = collectionPromptState{Kind: kind, CollectionID: id, Input: input}
	m.Mode = ModeCollectionPrompt
	return m
}

func (m Model) handleCollectionPromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.Mode = ModeBrowse
		return m, nil
	case "enter":
		return m.submitCollectionPrompt()
	}
	var cmd tea.Cmd
	m.CollectionPrompt.Input, cmd = m.CollectionPrompt.Input.Update(msg)
	return m, cmd
}

// submitCollectionPrompt keeps the prompt open if something went wrong.
func (m Model) submitCollectionPrompt() (tea.Model, tea.Cmd) {
	prompt := m.CollectionPrompt
	value := strings.TrimSpace(prompt.Input.Value())
	if value == "" {
		return m, nil
	}
	switch prompt.Kind {
	case promptImport:
		m.Mode = ModeBrowse
		m.Notice = "Importing..."
		return m, importCmd(m.Store, m.Origin, splitSources(value))
	case promptNewCollection:
		created, err := m.Store.AddCollection(storage.Collection{Name: value})
		if err != nil {
			return m.reportSave(err), nil
		}
		m.Mode = ModeBrowse
		return m.showCollection(created.ID), nil
	case promptRenameCollection:
		if err := m.Store.UpdateCollection(prompt.CollectionID, func(c *storage.Collection) { c.Name = value }); err != nil {
			return m.reportSave(err), nil
		}
	}
	m.Mode = ModeBrowse
	return m.refreshSavedRequests(), nil
}

// showCollection reloads the list and selects a collection in it.
func (m Model) showCollection(id string) Model {
	if m.Search.Query != "" {
		m = m.clearSearch()
	}
	m = m.refreshSavedRequests()
	m.ActivePanel, m.RightScroll = PanelLeft, 0
	m = m.reveal(FlatListItem{Type: ItemCollection, ID: collectionItemID(id), CollectionID: id})
	return m
}

func (s collectionPromptState) View(height, width int) string {
	title, label, hint := "NEW COLLECTION", "Name", "Enter: create  Esc: cancel"
	switch s.Kind {
	case promptRenameCollection:
		title, hint = "RENAME COLLECTION", "Enter: save  Esc: cancel"
	case promptImport:
		title, label = "ADD OPENAPI SPECS", "Files or URLs, separated by spaces"
		hint = "Quote paths with spaces. Enter: add  Esc: cancel"
	}
	content := lipgloss.JoinVertical(lipgloss.Left,
		lipgloss.NewStyle().Bold(true).Foreground(activeBorderColor).Render(title),
		"",
		dimStyle.Render(label),
		cyanStyle.Render("> ")+s.Input.View(),
		"",
		dimStyle.Render(hint),
	)
	box := lipgloss.NewStyle().
		Border(lipgloss.DoubleBorder()).
		BorderForeground(activeBorderColor).
		Padding(1, 2).
		Width(62).
		Render(content)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

// splitSources splits a list of paths and URLs at spaces. Files dropped
// onto a terminal arrive quoted or with escaped spaces; a lone existing
// path needs neither.
func splitSources(s string) []string {
	if _, err := os.Stat(s); err == nil {
		return []string{s}
	}
	var out []string
	var word strings.Builder
	var quote rune
	started := false
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(c)
		case c == '\'' || c == '"':
			quote, started = c, true
		// A backslash before a letter separates folders on Windows.
		case c == '\\' && i+1 < len(runes) && !unicode.IsLetter(runes[i+1]) && !unicode.IsDigit(runes[i+1]):
			i++
			word.WriteRune(runes[i])
			started = true
		case unicode.IsSpace(c):
			if started {
				out = append(out, word.String())
			}
			word.Reset()
			started = false
		default:
			word.WriteRune(c)
			started = true
		}
	}
	if started {
		out = append(out, word.String())
	}
	return out
}

// importedCollection is a collection whose spec was added or updated.
type importedCollection struct {
	storage.Collection
	spec    *openapi.ParsedSpec
	updated bool
}

// collectionsImportedMsg carries what was imported, and the first failure.
type collectionsImportedMsg struct {
	imported []importedCollection
	err      error
}

// importCmd reads all specs before storing any. mainOrigin is where the
// project's main spec is from.
func importCmd(store *storage.Store, mainOrigin string, sources []string) tea.Cmd {
	return func() tea.Msg {
		type fetched struct {
			source string
			data   []byte
			spec   *openapi.ParsedSpec
		}
		var specs []fetched
		for _, source := range sources {
			source, data, spec, err := runner.FetchSpec(source)
			if err == nil && source == mainOrigin {
				err = errors.New("this is the main spec already; Ctrl+r outside of collections updates it")
			}
			if err != nil {
				return collectionsImportedMsg{err: fmt.Errorf("nothing changed: %w", err)}
			}
			specs = append(specs, fetched{source, data, spec})
		}
		var msg collectionsImportedMsg
		for _, f := range specs {
			c, updated, err := store.ImportCollection(runner.SpecTitle(f.spec), f.source, f.data)
			if err != nil {
				msg.err = fmt.Errorf("%s: %w", f.source, err)
				break
			}
			msg.imported = append(msg.imported, importedCollection{c, f.spec, updated})
		}
		return msg
	}
}

func (m Model) applyImport(msg collectionsImportedMsg) Model {
	var summaries []string
	m.Specs = maps.Clone(m.Specs)
	for _, i := range msg.imported {
		m.Specs[i.ID] = newCollectionSpec(i.ID, i.spec, nil)
		verb := "Added "
		if i.updated {
			verb = "Updated "
		}
		summaries = append(summaries, fmt.Sprintf("%s%s: %d operations", verb, i.Name, len(i.spec.Endpoints)))
	}
	switch {
	// The user may be in the middle of something else by now, and an update
	// leaves the selection alone.
	case len(msg.imported) > 0 && !msg.imported[0].updated && m.Mode == ModeBrowse && !m.isEditingText():
		m = m.showCollection(msg.imported[0].ID)
	default:
		m = m.refreshSavedRequests()
	}
	m.Notice = strings.Join(summaries, "; ")
	if msg.err != nil {
		m.Notice = request.Printable(msg.err.Error())
	}
	return m
}

// collectionSpec is a collection's loaded spec; err says why there is none.
type collectionSpec struct {
	*openapi.ParsedSpec
	endpoints map[string][]openapi.ParsedEndpoint // by tag
	err       error
}

func newCollectionSpec(id string, spec *openapi.ParsedSpec, err error) collectionSpec {
	if spec == nil {
		return collectionSpec{err: err}
	}
	for i := range spec.Endpoints {
		spec.Endpoints[i].CollectionID = id
	}
	return collectionSpec{ParsedSpec: spec, endpoints: openapi.GetEndpointsByTag(spec.Endpoints)}
}

// loadSpecs loads the specs of collections that are new in m.Collections
// and forgets those of deleted ones.
func (m Model) loadSpecs() Model {
	specs := map[string]collectionSpec{}
	for _, c := range m.Collections {
		spec, loaded := m.Specs[c.ID]
		if !loaded {
			spec = newCollectionSpec(c.ID, nil, nil)
			if c.Spec != "" {
				parsed, err := runner.LoadSpec(m.Store, c)
				spec = newCollectionSpec(c.ID, parsed, err)
			}
		}
		specs[c.ID] = spec
	}
	m.Specs = specs
	return m
}

// specOf returns the spec and selected server that apply to a collection:
// its own, or the main ones for a group without a spec and for id "".
func (m Model) specOf(id string) (*openapi.ParsedSpec, int) {
	if c := m.collection(id); c != nil && m.Specs[id].ParsedSpec != nil {
		return m.Specs[id].ParsedSpec, c.Server
	}
	return m.Spec, m.SelectedServer
}

// variables are those that apply in a collection.
func (m Model) variables(id string) map[string]string {
	vars := map[string]string{}
	if c := m.collection(id); c != nil {
		maps.Copy(vars, c.Variables)
	}
	maps.Copy(vars, runner.ActiveEnvironment(m.Store).Vars)
	return vars
}

// baseURL is where a collection's requests go.
func (m Model) baseURL(id string) string {
	spec, server := m.specOf(id)
	return runner.ResolveBaseURL(spec.Spec.Servers, server, m.variables(id))
}

func (m Model) cycleCollectionServer(c *storage.Collection) Model {
	own := m.Specs[c.ID].ParsedSpec
	if own == nil || len(own.Spec.Servers) < 2 {
		m.Notice = c.Name + " has no other servers"
		return m
	}
	err := m.Store.UpdateCollection(c.ID, func(c *storage.Collection) { c.Server = (c.Server + 1) % len(own.Spec.Servers) })
	return m.refreshSavedRequests().reportSave(err)
}

// collectionAuthState edits the auth of the collection ID.
type collectionAuthState struct {
	ID   string
	Form authFormState
}

func (m Model) enterCollectionAuth(c *storage.Collection) Model {
	form := newAuthForm(c.Auth, m.schemesFor(c.ID))
	form.Title = "AUTH OF " + ansi.Truncate(c.Name, 40, "..")
	form.Hint = "inherit: use the main spec's auth (i, then Tab)"
	if c.Spec != "" {
		form.Hint = "inherit: use what its spec asks for (i, then Tab)"
	}
	m.CollectionAuth = collectionAuthState{c.ID, form}
	return m
}

// describeSchemes lists a spec's security schemes and their credentials.
func (m Model) describeSchemes(id string) string {
	spec, _ := m.specOf(id)
	var schemes []string
	for _, name := range authSchemeNames(spec) {
		label := authSchemeLabel(spec.Spec.Components.SecuritySchemes[name])
		schemes = append(schemes, request.Printable(name+", "+label)+" ("+m.credentialNote(id, name)+")")
	}
	return strings.Join(schemes, "; ")
}

func (m Model) handleCollectionAuthKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	form, result, cmd := m.CollectionAuth.Form.Update(msg)
	m.CollectionAuth.Form = form
	switch result {
	case authFormSaved:
		if err := m.Store.UpdateCollection(m.CollectionAuth.ID, func(c *storage.Collection) { c.Auth = form.auth() }); err != nil {
			return m.reportSave(err), nil
		}
		m = m.refreshSavedRequests()
		fallthrough
	case authFormCancelled:
		m.CollectionAuth = collectionAuthState{}
	}
	return m, cmd
}

// variablesEditedMsg carries a collection's variables back from the
// external editor.
type variablesEditedMsg struct {
	id   string
	text string
	err  error
}

const variablesHeader = "# Variables of this collection, one key=value per line.\n# The active environment wins over them.\n"

func editVariablesCmd(c *storage.Collection) tea.Cmd {
	id := c.ID
	return editTextCmd(variablesHeader+formatVariables(c.Variables), "tuiagger-variables-*.txt", func(text string, err error) tea.Msg {
		return variablesEditedMsg{id, text, err}
	})
}

// formatVariables writes one line per variable. Values that wouldn't
// survive that are written as JSON strings.
func formatVariables(vars map[string]string) string {
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(vars)) {
		value := vars[key]
		if strings.ContainsAny(value, "\r\n") || value != strings.TrimSpace(value) || strings.HasPrefix(value, `"`) {
			encoded, _ := json.Marshal(value) // a string can't fail
			value = string(encoded)
		}
		b.WriteString(key + "=" + value + "\n")
	}
	return b.String()
}

func parseVariables(text string) (map[string]string, error) {
	vars := map[string]string{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" {
			return nil, fmt.Errorf("not saved: %q is not key=value", ansi.Truncate(line, 30, ".."))
		}
		var decoded string
		if strings.HasPrefix(value, `"`) && json.Unmarshal([]byte(value), &decoded) == nil {
			value = decoded
		}
		vars[key] = value
	}
	return vars, nil
}

func (m Model) applyEditedVariables(msg variablesEditedMsg) Model {
	vars, err := parseVariables(msg.text)
	if msg.err != nil {
		err = errors.New("Editor failed: " + msg.err.Error())
	}
	if err == nil {
		err = m.Store.UpdateCollection(msg.id, func(c *storage.Collection) { c.Variables = vars })
	}
	if err != nil {
		return m.reportSave(err)
	}
	m = m.refreshSavedRequests()
	m.Notice = fmt.Sprintf("%d variables saved", len(vars))
	return m
}

// canRename reports whether R and D work on a row.
func (m Model) canRename(item FlatListItem) bool {
	if item.Type != ItemTag || item.CollectionID == "" {
		return item.Type == ItemCollection || (item.Type == ItemTag && m.isCustomTag(item.TagName))
	}
	spec := m.Specs[item.CollectionID].ParsedSpec
	return spec == nil || !slices.Contains(spec.Tags, item.TagName)
}

// handleDeleteConfirmKey takes over the keyboard until the question is
// answered.
func (m Model) handleDeleteConfirmKey(key string) Model {
	item := m.DeleteConfirm
	switch key {
	case "n", "esc":
		m.DeleteConfirm = nil
	case "y":
		m.DeleteConfirm = nil
		if m.Store == nil {
			return m
		}
		var err error
		switch item.Type {
		case ItemCollection:
			err = m.Store.DeleteCollection(item.CollectionID)
		case ItemSavedRequest:
			_, err = m.Store.DeleteSavedRequest(item.SavedRequest.ID)
		default:
			_, err = m.Store.DeleteCustomTag(item.CollectionID, item.TagName)
		}
		m = m.reportSave(err)
		if err == nil && m.Mode == ModeManual {
			m = m.exitManual()
		}
		m.RightScroll = 0
		return m.refreshSavedRequests()
	}
	return m
}

// confirmDeleteRequest asks before deleting, from the list or the builder.
func (m Model) confirmDeleteRequest(r *storage.SavedRequest) Model {
	m.DeleteConfirm = &FlatListItem{Type: ItemSavedRequest, SavedRequest: r}
	return m
}

func (m Model) deleteQuestion() string {
	item := m.DeleteConfirm
	switch {
	case item.Type == ItemSavedRequest:
		return fmt.Sprintf("Delete the saved request %s? y / n", item.SavedRequest.Name)
	case item.Type == ItemCollection:
		return fmt.Sprintf("Delete the collection %s with its spec, auth and %d saved requests? y / n", item.Collection.Name, m.savedIn(item.CollectionID))
	case item.CollectionID != "":
		return fmt.Sprintf("Delete the folder %s? Its requests stay in the collection. y / n", item.TagName)
	}
	return fmt.Sprintf("Delete the tag %s? y / n", item.TagName)
}

// collectionSize counts endpoints and saved requests.
func (m Model) collectionSize(id string) int {
	n := m.savedIn(id)
	if spec := m.Specs[id].ParsedSpec; spec != nil {
		n += len(spec.Endpoints)
	}
	return n
}

func (m Model) savedIn(id string) int {
	n := 0
	for _, r := range m.SavedRequests {
		if r.CollectionID == id {
			n++
		}
	}
	return n
}

func (m Model) collection(id string) *storage.Collection {
	i := slices.IndexFunc(m.Collections, func(c storage.Collection) bool { return c.ID == id })
	if i < 0 {
		return nil
	}
	return &m.Collections[i]
}

// describeAuth names the auth a request will be sent with, and where it is
// inherited from.
func (m Model) describeAuth(req storage.ManualRequestState) string {
	c := m.collection(req.CollectionID)
	if req.Auth != nil || c == nil || c.Auth == nil {
		return describeRequestAuth(req.Auth)
	}
	return "inherit from " + c.Name + " (" + describeRequestAuth(c.Auth) + ")"
}

// renderCollectionLines is browse mode's View for a selected collection.
func (m Model) renderCollectionLines(c *storage.Collection, width int) []string {
	banner := dimStyle.Render("[ ") + cyanStyle.Render("Auth (a)") + dimStyle.Render(" ][ ") + cyanStyle.Render("Variables (V)") +
		dimStyle.Render(" ][ ") + cyanStyle.Render("New request (m)") + dimStyle.Render(" ][ Rename (R) ][ Delete (D) ]")
	lines := []string{
		yellowStyle.Render("COLLECTION ") + boldStyle.Render(c.Name),
		dimStyle.Render(strings.Repeat("─", width)),
		lipgloss.NewStyle().Width(width).Align(lipgloss.Right).Render(banner),
	}
	own := m.Specs[c.ID]
	if own.ParsedSpec != nil {
		info := own.Spec.Info
		lines = append(lines, dimStyle.Render(request.Printable(info.Title+"  v"+info.Version+"  OpenAPI "+own.Spec.OpenAPI)))
		lines = append(append(lines, renderSpecInfo(own.Spec, width)...), "")
	}
	if own.err != nil {
		lines = append(lines, lipgloss.NewStyle().Foreground(color5xx).Render("spec not loaded: "+request.Printable(own.err.Error())))
	}
	wrapped := func(text string) {
		lines = append(lines, strings.Split(ansi.Wrap(text, width, ""), "\n")...)
	}
	server := dimStyle.Render("server: ") + m.baseURL(c.ID)
	if own.ParsedSpec != nil && len(own.Spec.Servers) > 1 {
		server += dimStyle.Render("  (s: next)")
	}
	lines = append(lines, server)
	schemes := m.describeSchemes(c.ID)
	switch {
	case c.Auth != nil:
		lines = append(lines, dimStyle.Render("auth: ")+describeRequestAuth(c.Auth))
		if schemes != "" {
			wrapped(dimStyle.Render("replaces what the spec asks for: ") + schemes)
		}
	case schemes != "":
		wrapped(dimStyle.Render("auth: ") + schemes + dimStyle.Render("  (i, then Tab: set)"))
	default:
		lines = append(lines, dimStyle.Render("auth: ")+"its spec asks for none"+dimStyle.Render("  (a: set)"))
	}
	if c.Source != "" {
		wrapped(dimStyle.Render("imported from: ") + request.Printable(c.Source) + dimStyle.Render("  (Ctrl+r: update)"))
	}
	if len(c.Variables) > 0 {
		lines = append(lines, "", boldStyle.Render("VARIABLES"))
		for _, key := range slices.Sorted(maps.Keys(c.Variables)) {
			line := request.Printable(key)
			if c.Variables[key] == "" {
				line += dimStyle.Render("  (empty)")
			}
			lines = append(lines, line)
		}
	}
	if own.ParsedSpec != nil && len(own.Problems) > 0 {
		lines = append(lines, "", boldStyle.Render("SPEC PROBLEMS"))
		for _, problem := range own.Problems {
			wrapped(yellowStyle.Render(request.Printable(problem)))
		}
	}
	return lines
}

// renderMainLines is the same for the main spec.
func (m Model) renderMainLines(width int) []string {
	info := m.Spec.Spec.Info
	banner := dimStyle.Render("[ ") + cyanStyle.Render("Auth (a)") + dimStyle.Render(" ][ ") + cyanStyle.Render("New request (m)") + dimStyle.Render(" ]")
	lines := []string{
		yellowStyle.Render("MAIN SPEC ") + boldStyle.Render(ansi.Truncate(m.mainTitle(), max(width-10, 4), "..")),
		dimStyle.Render(strings.Repeat("─", width)),
		lipgloss.NewStyle().Width(width).Align(lipgloss.Right).Render(banner),
		dimStyle.Render(request.Printable("v" + info.Version + "  OpenAPI " + m.Spec.Spec.OpenAPI)),
	}
	lines = append(append(lines, renderSpecInfo(m.Spec.Spec, width)...), "")
	wrapped := func(text string) {
		lines = append(lines, strings.Split(ansi.Wrap(text, width, ""), "\n")...)
	}
	server := dimStyle.Render("server: ") + m.baseURL("")
	if len(m.Spec.Spec.Servers) > 1 {
		server += dimStyle.Render("  (s: next)")
	}
	lines = append(lines, server)
	schemes := m.describeSchemes("")
	if schemes == "" {
		schemes = "the spec asks for none"
	}
	wrapped(dimStyle.Render("auth: ") + schemes)
	if m.Origin != "" {
		wrapped(dimStyle.Render("imported from: ") + request.Printable(m.Origin) + dimStyle.Render("  (Ctrl+r: update)"))
	}
	return lines
}

func renderSavedList(requests []storage.SavedRequest, width int) []string {
	var lines []string
	for _, r := range requests {
		method := lipgloss.NewStyle().Foreground(MethodColor(r.Method)).Bold(true).Render(padRight(strings.ToUpper(r.Method), 7))
		lines = append(lines, method+ansi.Truncate(r.Name, max(width-8, 4), ".."))
	}
	return lines
}
