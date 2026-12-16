package tui

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/openapi"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/storage"
)

// oauthLoginTimeout bounds the whole exchange, including the time the user
// spends in the browser.
const oauthLoginTimeout = 3 * time.Minute

// oauthTokenMsg carries the result of a token request.
type oauthTokenMsg struct {
	scheme string
	token  string
	err    error
}

type oauthField struct {
	label string
	input textinput.Model
}

// oauthFormState is the "get a token" form of the AUTH section. Flow is
// cycled when the scheme supports several.
type oauthFormState struct {
	Active bool
	Scheme string
	Flows  []openapi.OAuthFlow
	Flow   int
	Focus  int
	Fields []oauthField

	discoveryURL string
}

const (
	fieldClientID     = "client id"
	fieldClientSecret = "client secret"
	fieldUsername     = "username"
	fieldPassword     = "password"
	fieldScopes       = "scopes"
)

// supportsTokenForm reports whether a token can be requested for scheme. The
// implicit flow returns it in a URL fragment only a browser page can read.
func supportsTokenForm(scheme openapi.SecurityScheme) bool {
	return len(tokenFlows(scheme)) > 0
}

func tokenFlows(scheme openapi.SecurityScheme) []openapi.OAuthFlow {
	if scheme.Type == "openIdConnect" && scheme.OpenIDConnectURL != "" {
		return []openapi.OAuthFlow{
			{Type: openapi.FlowAuthorizationCode, Scopes: []string{"openid"}},
			{Type: openapi.FlowClientCredentials},
		}
	}
	var out []openapi.OAuthFlow
	for _, f := range scheme.Flows {
		if f.Type != openapi.FlowImplicit {
			out = append(out, f)
		}
	}
	return out
}

func newOAuthForm(name string, scheme openapi.SecurityScheme, saved storage.OAuthClient) oauthFormState {
	f := oauthFormState{Active: true, Scheme: name, Flows: tokenFlows(scheme), discoveryURL: scheme.OpenIDConnectURL}
	add := func(label, value string, secret bool) {
		in := newTextInput()
		in.Prompt = ""
		in.SetValue(value)
		if secret {
			in.EchoMode = textinput.EchoPassword
		}
		f.Fields = append(f.Fields, oauthField{label, in})
	}
	add(fieldClientID, saved.ClientID, false)
	add(fieldClientSecret, saved.ClientSecret, true)
	add(fieldUsername, saved.Username, false)
	add(fieldPassword, "", true)
	scopes := saved.Scopes
	if scopes == "" {
		scopes = strings.Join(f.Flows[0].Scopes, " ")
	}
	add(fieldScopes, scopes, false)
	return f.focus(0)
}

func (f oauthFormState) flow() openapi.OAuthFlow { return f.Flows[f.Flow] }

// shown reports whether a field applies to the selected flow.
func (f oauthFormState) shown(i int) bool {
	label := f.Fields[i].label
	return (label != fieldUsername && label != fieldPassword) || f.flow().Type == openapi.FlowPassword
}

func (f oauthFormState) focus(i int) oauthFormState {
	fields := append([]oauthField(nil), f.Fields...)
	for j := range fields {
		fields[j].input.Blur()
	}
	fields[i].input.Focus()
	f.Fields, f.Focus = fields, i
	return f
}

func (f oauthFormState) moveFocus(step int) oauthFormState {
	i := f.Focus
	for {
		i = (i + step + len(f.Fields)) % len(f.Fields)
		if f.shown(i) {
			return f.focus(i)
		}
	}
}

func (f oauthFormState) value(label string) string {
	for _, field := range f.Fields {
		if field.label == label {
			return strings.TrimSpace(field.input.Value())
		}
	}
	return ""
}

func (f oauthFormState) client() storage.OAuthClient {
	return storage.OAuthClient{
		ClientID: f.value(fieldClientID), ClientSecret: f.value(fieldClientSecret),
		Username: f.value(fieldUsername), Scopes: f.value(fieldScopes),
	}
}

type oauthFormResult int

const (
	oauthFormOpen oauthFormResult = iota
	oauthFormCancelled
	oauthFormSubmitted
)

func (f oauthFormState) Update(msg tea.KeyMsg) (oauthFormState, oauthFormResult, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return f, oauthFormCancelled, nil
	case "enter":
		return f, oauthFormSubmitted, nil
	case "tab", "down":
		return f.moveFocus(1), oauthFormOpen, nil
	case "shift+tab", "up":
		return f.moveFocus(-1), oauthFormOpen, nil
	case "ctrl+n":
		f.Flow = (f.Flow + 1) % len(f.Flows)
		return f.focus(0), oauthFormOpen, nil
	}
	var cmd tea.Cmd
	f.Fields = append([]oauthField(nil), f.Fields...)
	f.Fields[f.Focus].input, cmd = f.Fields[f.Focus].input.Update(msg)
	return f, oauthFormOpen, cmd
}

// tokenCmd requests the token in the background. {{env}} references in the
// fields are resolved first.
func (f oauthFormState) tokenCmd(client request.HTTPClient, envVars map[string]string) tea.Cmd {
	flow, scheme, discoveryURL := f.flow(), f.Scheme, f.discoveryURL
	value := func(label string) string { return request.Interpolate(f.value(label), envVars) }
	cfg := request.OAuthConfig{
		Flow: flow.Type, AuthorizationURL: flow.AuthorizationURL, TokenURL: flow.TokenURL,
		ClientID: value(fieldClientID), ClientSecret: value(fieldClientSecret),
		Username: value(fieldUsername), Password: value(fieldPassword), Scopes: value(fieldScopes),
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), oauthLoginTimeout)
		defer cancel()
		var err error
		if discoveryURL != "" {
			if cfg, err = request.DiscoverOpenID(ctx, client, discoveryURL, cfg); err != nil {
				return oauthTokenMsg{scheme: scheme, err: err}
			}
		}
		token, err := request.FetchToken(ctx, client, cfg, openBrowser)
		return oauthTokenMsg{scheme: scheme, token: token, err: err}
	}
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}

func (f oauthFormState) View(width int) []string {
	flow := f.flow()
	heading := "    " + boldStyle.Render("Get token") + dimStyle.Render("  flow: ") + cyanStyle.Render(flow.Type)
	hints := "Tab: next field  Enter: request token  Esc: cancel"
	if len(f.Flows) > 1 {
		hints = "Ctrl+n: next flow  " + hints
	}
	lines := []string{heading + "  " + dimStyle.Render(hints)}
	// Show where the secret goes: this URL is chosen by the spec's author.
	if flow.TokenURL != "" {
		lines = append(lines, "    "+dimStyle.Render("sent to "+flow.TokenURL))
	} else {
		lines = append(lines, "    "+dimStyle.Render("endpoints from "+f.discoveryURL))
	}
	if flow.Type == openapi.FlowAuthorizationCode {
		lines = append(lines, "    "+dimStyle.Render("redirect URL to register: "+request.OAuthRedirectURL))
	}
	for i, field := range f.Fields {
		if !f.shown(i) {
			continue
		}
		style := lipgloss.NewStyle()
		cursor := "      "
		if i == f.Focus {
			cursor, style = "    "+cyanStyle.Render("> "), cyanStyle
		}
		lines = append(lines, cursor+style.Render(padRight(field.label, 15))+inputView(field.input, width-21))
	}
	return lines
}
