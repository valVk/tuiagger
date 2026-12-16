package tui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/storage"
)

// authFormState edits a manual request's or a collection's own
// authentication. The type row
// is followed by that type's text fields.
type authFormState struct {
	Active bool
	Title  string // "" for a request's auth
	Hint   string
	// Types are the RequestAuth types plus "inherit" and one entry per spec
	// scheme, as "scheme: name".
	Types  []string
	Type   int
	In     int // index into apiKeyLocations
	Focus  int // 0 is the type row
	Inputs []textinput.Model
}

const (
	authInherit      = "inherit"
	authSchemePrefix = "scheme: "
)

var apiKeyLocations = []string{"header", "query", "cookie"}

func newAuthForm(current *storage.RequestAuth, schemes []string) authFormState {
	f := authFormState{Active: true, Types: []string{authInherit, storage.AuthNone, storage.AuthBearer, storage.AuthBasic, storage.AuthAPIKey}}
	for _, name := range schemes {
		f.Types = append(f.Types, authSchemePrefix+name)
	}
	if current == nil {
		return f
	}
	selected := current.Type
	if current.Type == storage.AuthSchemes {
		// Usually one scheme; a combination can be kept but not built here.
		selected = authSchemePrefix + strings.Join(current.Schemes, " + ")
		if !slices.Contains(f.Types, selected) {
			f.Types = append(f.Types, selected)
		}
	}
	f.Type = max(slices.Index(f.Types, selected), 0)
	f.In = max(slices.Index(apiKeyLocations, current.In), 0)
	f = f.withFields()
	switch current.Type {
	case storage.AuthBearer:
		f.Inputs[0].SetValue(current.Value)
	case storage.AuthBasic:
		user, password, _ := strings.Cut(current.Value, ":")
		f.Inputs[0].SetValue(user)
		f.Inputs[1].SetValue(password)
	case storage.AuthAPIKey:
		f.Inputs[0].SetValue(current.Name)
		f.Inputs[1].SetValue(current.Value)
	}
	return f
}

func (f authFormState) labels() []string {
	switch f.Types[f.Type] {
	case storage.AuthBearer:
		return []string{"Token"}
	case storage.AuthBasic:
		return []string{"User", "Password"}
	case storage.AuthAPIKey:
		return []string{"Name", "Value"}
	}
	return nil
}

// withFields creates empty inputs for the selected type.
func (f authFormState) withFields() authFormState {
	f.Inputs = nil
	for range f.labels() {
		input := newTextInput()
		input.Prompt = ""
		f.Inputs = append(f.Inputs, input)
	}
	return f
}

// auth is the form's content; nil means inherit.
func (f authFormState) auth() *storage.RequestAuth {
	kind := f.Types[f.Type]
	if name, ok := strings.CutPrefix(kind, authSchemePrefix); ok {
		return &storage.RequestAuth{Type: storage.AuthSchemes, Schemes: strings.Split(name, " + ")}
	}
	value := func(i int) string { return f.Inputs[i].Value() }
	switch kind {
	case storage.AuthNone:
		return &storage.RequestAuth{Type: kind}
	case storage.AuthBearer:
		return &storage.RequestAuth{Type: kind, Value: strings.TrimSpace(value(0))}
	case storage.AuthBasic:
		return &storage.RequestAuth{Type: kind, Value: value(0) + ":" + value(1)}
	case storage.AuthAPIKey:
		return &storage.RequestAuth{Type: kind, Name: strings.TrimSpace(value(0)), Value: value(1), In: apiKeyLocations[f.In]}
	}
	return nil
}

type authFormResult int

const (
	authFormNone authFormResult = iota
	authFormCancelled
	authFormSaved
)

func (f authFormState) Update(msg tea.KeyMsg) (authFormState, authFormResult, tea.Cmd) {
	isAPIKey := f.Types[f.Type] == storage.AuthAPIKey
	rows := 1 + len(f.Inputs)
	if isAPIKey {
		rows++ // where the key goes
	}
	focus := func(row int) {
		f.Focus = (row + rows) % rows
		f.Inputs = slices.Clone(f.Inputs)
		for i := range f.Inputs {
			f.Inputs[i].Blur()
			if i == f.Focus-1 {
				f.Inputs[i].Focus()
			}
		}
	}
	key := msg.String()
	switch key {
	case "esc":
		return f, authFormCancelled, nil
	case "enter":
		return f, authFormSaved, nil
	case "tab", "down":
		focus(f.Focus + 1)
		return f, authFormNone, nil
	case "shift+tab", "up":
		focus(f.Focus - 1)
		return f, authFormNone, nil
	}
	step := map[string]int{"left": -1, "right": 1}[key]
	switch {
	case f.Focus == 0:
		if step != 0 {
			f.Type = (f.Type + step + len(f.Types)) % len(f.Types)
			f = f.withFields()
		}
		return f, authFormNone, nil
	case isAPIKey && f.Focus == rows-1:
		if step != 0 {
			f.In = (f.In + step + len(apiKeyLocations)) % len(apiKeyLocations)
		}
		return f, authFormNone, nil
	}
	var cmd tea.Cmd
	f.Inputs = slices.Clone(f.Inputs)
	f.Inputs[f.Focus-1], cmd = f.Inputs[f.Focus-1].Update(msg)
	return f, authFormNone, cmd
}

func (f authFormState) View(height, width int) string {
	var lines []string
	row := func(label, value string) {
		style := dimStyle
		if len(lines) == f.Focus {
			style = cyanStyle
		}
		lines = append(lines, style.Render(padRight(label, 10))+value)
	}
	choice := func(value string) string { return dimStyle.Render("← ") + value + dimStyle.Render(" →") }
	row("Type", choice(f.Types[f.Type]))
	for i, label := range f.labels() {
		row(label, inputView(f.Inputs[i], 50))
	}
	if f.Types[f.Type] == storage.AuthAPIKey {
		row("Sent in", choice(apiKeyLocations[f.In]))
	}
	hint := f.Hint
	if hint == "" {
		hint = "inherit: use the collection's auth, or the spec's"
	}
	content := strings.Join([]string{
		lipgloss.NewStyle().Bold(true).Foreground(activeBorderColor).Width(56).Align(lipgloss.Center).Render(cmp.Or(f.Title, "REQUEST AUTH")),
		"", strings.Join(lines, "\n"), "",
		dimStyle.Render(hint),
		dimStyle.Render("{{variables}} can be used in every field"),
		dimStyle.Render("Tab: next field  ←/→: choose  Enter: save  Esc: cancel"),
	}, "\n")
	box := lipgloss.NewStyle().
		Border(lipgloss.DoubleBorder()).
		BorderForeground(activeBorderColor).
		Padding(1, 2).
		Width(64).
		Render(content)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) handleAuthFormKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	form, result, cmd := m.Manual.AuthForm.Update(msg)
	m.Manual.AuthForm = form
	if result == authFormSaved {
		m.Manual.Auth = form.auth()
	}
	if result != authFormNone {
		m.Manual.AuthForm = authFormState{}
	}
	return m, cmd
}

// describeRequestAuth names the kind of authentication without showing the
// credential.
func describeRequestAuth(a *storage.RequestAuth) string {
	switch {
	case a == nil:
		return "inherit from spec"
	case a.Type == storage.AuthSchemes:
		return strings.Join(a.Schemes, " + ")
	case a.Type == storage.AuthAPIKey:
		return "apikey " + a.Name + " in " + a.In
	}
	return a.Type
}
