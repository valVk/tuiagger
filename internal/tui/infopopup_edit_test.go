package tui

import (
	"strings"
	"testing"

	"github.com/valVK/tuiagger/internal/runner"
)

// gotoInfoSection opens the info popup (if not already open) and presses
// Tab until the requested section is active — avoids hard-coding how many
// sections precede it (Auth is conditionally skipped when the spec has no
// security schemes).
func gotoInfoSection(m Model, section infoSection) Model {
	if !m.ShowInfo {
		m = step(m, ",")
	}
	for i := 0; i < 5 && m.Info.Section != section; i++ {
		m = step(m, "tab")
	}
	return m
}

func TestAuthEditSetsCredentialViaEnter(t *testing.T) {
	m := modelWithStore(t)
	names := authSchemeNames(m.Spec)
	if len(names) == 0 {
		t.Skip("fixture has no security schemes")
	}
	m = gotoInfoSection(m, infoAuth)
	if m.Info.Section != infoAuth {
		t.Fatalf("expected to reach the Auth section")
	}

	m = step(m, "enter")
	if !m.Info.Auth.Editing || m.Info.Auth.Scheme != names[0] {
		t.Fatalf("expected editing to start for %q, got Editing=%v Scheme=%q", names[0], m.Info.Auth.Editing, m.Info.Auth.Scheme)
	}

	m = typeText(m, "sekret-token")
	m = step(m, "enter")
	if m.Info.Auth.Editing {
		t.Errorf("expected editing to stop after enter")
	}
	if got := m.Store.LoadAuth().Credentials[names[0]]; got != "sekret-token" {
		t.Errorf("expected credential persisted, got %q", got)
	}
}

func TestAuthClearCredential(t *testing.T) {
	m := modelWithStore(t)
	names := authSchemeNames(m.Spec)
	if len(names) < 2 {
		t.Fatal("fixture needs two security schemes")
	}
	m = gotoInfoSection(m, infoAuth)
	m = step(m, "x")
	if m.Info.Auth.Clearing != "" {
		t.Error("asks to clear a credential that is not set")
	}
	for _, name := range names[:2] {
		if err := m.Store.SetCredential(name, "secret"); err != nil {
			t.Fatal(err)
		}
	}

	m = step(m, "x")
	if !strings.Contains(stripANSI(m.View()), "Clear the credential of "+names[0]+"? y / n") {
		t.Error("no question shown")
	}
	m = step(m, "esc")
	if !m.ShowInfo || m.Info.Auth.Clearing != "" || m.Store.LoadAuth().Credentials[names[0]] != "secret" {
		t.Error("Esc should only dismiss the question")
	}

	m = step(step(m, "x"), "y")
	creds := m.Store.LoadAuth().Credentials
	if _, ok := creds[names[0]]; ok || creds[names[1]] != "secret" {
		t.Errorf("only %s should be cleared, got %v", names[0], creds)
	}
	if m.Info.Auth.Clearing != "" || !strings.Contains(stripANSI(m.View()), "not set") {
		t.Error("the cleared credential is still shown")
	}
}

func TestAuthEditEscAlsoCommits(t *testing.T) {
	m := modelWithStore(t)
	names := authSchemeNames(m.Spec)
	if len(names) == 0 {
		t.Skip("fixture has no security schemes")
	}
	m = gotoInfoSection(m, infoAuth)
	m = step(m, "enter")
	m = typeText(m, "abc")
	m = step(m, "esc")
	if m.Info.Auth.Editing {
		t.Errorf("expected Esc to exit edit mode")
	}
	if got := m.Store.LoadAuth().Credentials[names[0]]; got != "abc" {
		t.Errorf("expected Esc to commit like Enter (matches useAuthKeyboard.ts), got %q", got)
	}
	if !m.ShowInfo {
		t.Errorf("expected Esc to only exit the edit, not close the whole popup")
	}
}

func TestAuthEditingSwallowsIAndTab(t *testing.T) {
	m := modelWithStore(t)
	names := authSchemeNames(m.Spec)
	if len(names) == 0 {
		t.Skip("fixture has no security schemes")
	}
	m = gotoInfoSection(m, infoAuth)
	m = step(m, "enter")
	// 'i' and Tab must reach the textinput as literal characters, not
	// close the popup / switch sections while editing.
	m = typeText(m, "in")
	m = step(m, "tab")
	if !m.ShowInfo || !m.Info.Auth.Editing {
		t.Fatalf("expected popup to stay open and editing to continue")
	}
	if m.Info.Section != infoAuth {
		t.Errorf("expected Tab to be swallowed by the credential input, not switch sections")
	}
	if m.Info.Auth.Input.Value() != "in" {
		t.Errorf("expected 'i' typed into the input, got %q", m.Info.Auth.Input.Value())
	}
}

func TestEnvironmentAddActivateDelete(t *testing.T) {
	m := modelWithStore(t)
	m = gotoInfoSection(m, infoEnvironments)
	if m.Info.Section != infoEnvironments {
		t.Fatalf("expected to reach Environments section")
	}

	m = step(m, "o")
	if !m.Info.Environments.AddingEnv {
		t.Fatalf("expected 'n' to start adding an environment")
	}
	m = typeText(m, "dev")
	m = step(m, "enter")
	if m.Info.Environments.AddingEnv {
		t.Errorf("expected add-env mode to close")
	}
	envs := m.Store.LoadEnvironments().Environments
	if len(envs) != 1 || envs[0].Name != "dev" {
		t.Fatalf("expected environment 'dev' persisted, got %+v", envs)
	}

	m = step(m, "enter") // activate it (cursor is already on the only row)
	if got := m.Store.LoadEnvironments().ActiveIndex; got != 0 {
		t.Errorf("expected env 0 activated, got %d", got)
	}
	if runner.ActiveEnvironment(m.Store).Name != "dev" {
		t.Errorf("expected activeEnvName 'dev', got %q", runner.ActiveEnvironment(m.Store).Name)
	}

	out := m.View()
	if !strings.Contains(out, "env: dev") {
		t.Errorf("expected header to show active env badge, got:\n%s", out)
	}

	m = step(m, "x", "y")
	if len(m.Store.LoadEnvironments().Environments) != 0 {
		t.Errorf("expected 'x' to delete the environment")
	}
}

func TestEnvironmentVariableAddEditDelete(t *testing.T) {
	m := modelWithStore(t)
	if err := m.Store.AddEnvironment("dev"); err != nil {
		t.Fatal(err)
	}
	m = gotoInfoSection(m, infoEnvironments)

	m = step(m, "i") // enter edit view for the (only, selected) environment
	if m.Info.Environments.SubView != envViewEdit {
		t.Fatalf("expected 'e' to enter variable-edit view")
	}

	m = step(m, "i") // cursor starts on the add-new row
	if !m.Info.Environments.InsertingVar || !m.Info.Environments.IsNewVar {
		t.Fatalf("expected add-new-variable insert mode")
	}
	m = typeText(m, "API_KEY")
	m = step(m, "tab")
	m = typeText(m, "topsecret")
	m = step(m, "enter")

	vars := m.Store.LoadEnvironments().Environments[0].Variables
	if vars["API_KEY"] != "topsecret" {
		t.Fatalf("expected variable persisted, got %+v", vars)
	}

	// Edit the existing row back to cursor 0 and re-edit its value.
	m.Info.Environments.VarCursor = 0
	m = step(m, "a")
	if m.Info.Environments.IsNewVar || m.Info.Environments.EditingKey != "API_KEY" {
		t.Fatalf("expected to edit the existing API_KEY row, got IsNewVar=%v EditingKey=%q", m.Info.Environments.IsNewVar, m.Info.Environments.EditingKey)
	}
	m = step(m, "tab") // move to value field
	m = typeText(m, "-v2")
	m = step(m, "enter")
	vars = m.Store.LoadEnvironments().Environments[0].Variables
	if vars["API_KEY"] != "topsecret-v2" {
		t.Errorf("expected value updated, got %+v", vars)
	}

	m.Info.Environments.VarCursor = 0
	m = step(m, "x", "y")
	vars = m.Store.LoadEnvironments().Environments[0].Variables
	if len(vars) != 0 {
		t.Errorf("expected variable deleted, got %+v", vars)
	}

	m = step(m, "esc")
	if m.Info.Environments.SubView != envViewList {
		t.Errorf("expected Esc to return to the environment list")
	}
}

// TestEnvironmentVarTableRendersViaFullView is a coverage-gap fix:
// renderEnvVarTable is only reached from View() when ShowInfo, on the
// Environments section, in edit view — no existing test called View() in
// that exact state, so it had 0% coverage despite being fully wired.
func TestEnvironmentVarTableRendersViaFullView(t *testing.T) {
	m := modelWithStore(t)
	if err := m.Store.AddEnvironment("dev"); err != nil {
		t.Fatal(err)
	}
	if err := m.Store.SetEnvironmentVariable("dev", "API_KEY", "topsecret"); err != nil {
		t.Fatal(err)
	}
	m = gotoInfoSection(m, infoEnvironments)
	m = step(m, "i") // enter variable-edit view

	out := m.View()
	if !strings.Contains(out, "API_KEY") || !strings.Contains(out, "topsecret") {
		t.Errorf("expected the variable table to render via View(), got:\n%s", out)
	}
	if !strings.Contains(out, "Variables for") {
		t.Errorf("expected the 'Variables for <env>' heading, got:\n%s", out)
	}
}

func TestDisplayOr(t *testing.T) {
	if got := displayOr("value", "fallback"); got != "value" {
		t.Errorf("expected non-empty value preserved, got %q", got)
	}
	if got := displayOr("", "fallback"); got != "fallback" {
		t.Errorf("expected fallback for empty string, got %q", got)
	}
}

func TestQuitGuardedWhileEditingAuthOrEnvText(t *testing.T) {
	m := modelWithStore(t)
	names := authSchemeNames(m.Spec)
	if len(names) == 0 {
		t.Skip("fixture has no security schemes")
	}
	m = gotoInfoSection(m, infoAuth)
	m = step(m, "enter")
	m = typeText(m, "q")
	if !m.Info.Auth.Editing || m.Quitting {
		t.Errorf("expected 'q' to type into the credential field, not quit")
	}
	if m.Info.Auth.Input.Value() != "q" {
		t.Errorf("expected literal 'q' typed, got %q", m.Info.Auth.Input.Value())
	}
}
