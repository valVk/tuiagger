package tui

import (
	"slices"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/valVK/tuiagger/internal/request"
	"github.com/valVK/tuiagger/internal/storage"
)

type envView int

const (
	envViewList envView = iota
	envViewEdit
)

// environmentsPanelState backs the info popup's ENVIRONMENTS section —
// matches useEnvironmentsKeyboard.ts's whole state bundle: the list/edit
// sub-view, the variable table cursor and its own insert mode, and the
// "add a new environment" text entry. A nested widget under
// infoPopupState, not a Mode-routed component itself — see
// serversPanelState's doc comment.
//
// SubView (not "View") to avoid colliding with this type's own View
// render method.
type environmentsPanelState struct {
	// Envs is what the panel shows. Keys act on its names, not on positions
	// in the file, which another tuiagger may have changed since.
	Envs   storage.EnvironmentsStore
	Status string // why the last change was not saved

	Cursor  int // which environment row is selected in the list sub-view
	SubView envView

	VarCursor    int
	InsertingVar bool
	VarField     string // "key" | "value"
	EditingKey   string // which existing var is being edited
	IsNewVar     bool   // editing the add-new-variable row rather than an existing one
	KeyInput     textinput.Model
	ValueInput   textinput.Model

	// Deleting is the environment waiting for a confirmation, if any. A
	// name, as another tuiagger may change the positions meanwhile.
	Deleting string
	// DeletingVar is the same for a variable of the selected environment.
	DeletingVar string

	AddingEnv    bool
	NewNameInput textinput.Model
}

func newEnvironmentsPanelState() environmentsPanelState {
	return environmentsPanelState{
		KeyInput:     newCellInput(),
		ValueInput:   newCellInput(),
		NewNameInput: newCellInput(),
	}
}

// reload shows the stored environments, keeping the selected one selected.
func (e environmentsPanelState) reload(store *storage.Store) environmentsPanelState {
	if store == nil {
		return e
	}
	name := e.selected().Name
	e.Envs = store.LoadEnvironments()
	if i := slices.IndexFunc(e.Envs.Environments, func(env storage.Environment) bool { return env.Name == name }); i >= 0 {
		e.Cursor = i
		return e
	}
	e.Cursor = max(min(e.Cursor, len(e.Envs.Environments)-1), 0)
	e.SubView, e.InsertingVar = envViewList, false
	return e
}

// selected returns the environment under the cursor, or an unnamed one.
func (e environmentsPanelState) selected() storage.Environment {
	if e.Cursor >= len(e.Envs.Environments) {
		return storage.Environment{}
	}
	return e.Envs.Environments[e.Cursor]
}

// saved reports a change's outcome and shows the result.
func (e environmentsPanelState) saved(err error, store *storage.Store) environmentsPanelState {
	if err != nil {
		e.Status = err.Error()
	}
	return e.reload(store)
}

// UpdateListKey matches useEnvironmentsKeyboard.ts's list-view branch
// (envView === 'list').
func (e environmentsPanelState) UpdateListKey(key string, store *storage.Store) environmentsPanelState {
	e.Status = ""
	if e.SubView == envViewEdit {
		return e.updateEditNavKey(key, store)
	}

	envs := e.Envs.Environments
	switch key {
	case "enter":
		if len(envs) > 0 && store != nil {
			return e.saved(store.SetActiveEnvironment(e.selected().Name), store)
		}
	case "i", "a":
		if len(envs) > 0 {
			e.SubView = envViewEdit
			e.VarCursor = 0
		}
	case "o":
		e.AddingEnv = true
		e.NewNameInput.SetValue("")
		e.NewNameInput.Focus()
	case "x":
		if len(envs) > 0 && store != nil {
			e.Deleting = e.selected().Name
			return e
		}
	}
	return e.reload(store)
}

// UpdateDeleteKey takes over the keyboard until the question is answered.
func (e environmentsPanelState) UpdateDeleteKey(key string, store *storage.Store) environmentsPanelState {
	switch key {
	case "n", "esc":
		e.Deleting, e.DeletingVar = "", ""
	case "y":
		if name := e.DeletingVar; name != "" {
			e.DeletingVar = ""
			e.VarCursor = max(0, e.VarCursor-1)
			return e.saved(store.DeleteEnvironmentVariable(e.selected().Name, name), store)
		}
		name := e.Deleting
		e.Deleting = ""
		e.Cursor = max(0, e.Cursor-1)
		return e.saved(store.DeleteEnvironment(name), store)
	}
	return e
}

func (e environmentsPanelState) UpdateNewNameKey(msg tea.KeyMsg, store *storage.Store) (environmentsPanelState, tea.Cmd) {
	switch msg.String() {
	case "enter":
		name := strings.TrimSpace(e.NewNameInput.Value())
		e.Status = ""
		if name != "" && store != nil {
			if err := store.AddEnvironment(name); err != nil {
				return e.saved(err, store), nil
			}
			e = e.reload(store)
			e.Cursor = len(e.Envs.Environments) - 1
		}
		e.AddingEnv = false
		return e, nil
	case "esc":
		e.AddingEnv = false
		e.Status = ""
		return e, nil
	}
	var cmd tea.Cmd
	e.NewNameInput, cmd = e.NewNameInput.Update(msg)
	return e, cmd
}

// updateEditNavKey matches useEnvironmentsKeyboard.ts's envView === 'edit'
// branch (row navigation over an environment's variables, not currently
// inserting). Esc-to-go-back-to-the-list isn't in the TS source (it has no
// escape case here at all — envView can only change via Tab bouncing to
// another section and back, which leaves you stuck in 'edit' with no
// visible way out), but CLAUDE.md/HelpPopup.tsx both document "Esc: back
// to list" as the intended shortcut, so it's implemented here rather than
// left dead.
func (e environmentsPanelState) updateEditNavKey(key string, store *storage.Store) environmentsPanelState {
	vars := e.selected().Variables
	varCount := len(vars)
	totalRows := varCount + 1 // + add-new row

	switch key {
	case "esc":
		e.SubView = envViewList
	case "j", "down":
		e.VarCursor = min(e.VarCursor+1, totalRows-1)
	case "k", "up":
		e.VarCursor = max(e.VarCursor-1, 0)
	case "i", "a", "o":
		keys := sortedVarKeys(vars)
		if key == "o" {
			e.VarCursor = varCount
		}
		if e.VarCursor < len(keys) {
			k := keys[e.VarCursor]
			e.EditingKey = k
			e.IsNewVar = false
			e.KeyInput = startInsert(e.KeyInput, k, key)
			e.ValueInput = startInsert(e.ValueInput, vars[k], key)
		} else {
			e.EditingKey = ""
			e.IsNewVar = true
			e.KeyInput.SetValue("")
			e.ValueInput.SetValue("")
		}
		e.VarField = "key"
		e.InsertingVar = true
		e.KeyInput.Focus()
		e.ValueInput.Blur()
		return e
	case "x":
		keys := sortedVarKeys(vars)
		if e.VarCursor < len(keys) && store != nil {
			e.DeletingVar = keys[e.VarCursor]
			return e
		}
	}
	return e.reload(store)
}

func (e environmentsPanelState) UpdateVarEditKey(msg tea.KeyMsg, store *storage.Store) (environmentsPanelState, tea.Cmd) {
	switch msg.String() {
	case "tab":
		if e.VarField == "key" {
			e.VarField = "value"
			e.KeyInput.Blur()
			e.ValueInput.Focus()
		} else {
			e.VarField = "key"
			e.ValueInput.Blur()
			e.KeyInput.Focus()
		}
		return e, nil
	case "enter", "esc":
		e.InsertingVar = msg.String() != "esc"
		key := storage.VariableName(e.KeyInput.Value())
		e.Status = ""
		if key != "" && store != nil {
			if err := store.SetEnvironmentVariable(e.selected().Name, key, e.ValueInput.Value()); err != nil {
				return e.saved(err, store), nil
			}
			if old := e.EditingKey; old != "" && old != key {
				if err := store.DeleteEnvironmentVariable(e.selected().Name, old); err != nil {
					return e.saved(err, store), nil
				}
			}
		}
		e.InsertingVar = false
		return e.reload(store), nil
	}

	var cmd tea.Cmd
	if e.VarField == "key" {
		e.KeyInput, cmd = e.KeyInput.Update(msg)
	} else {
		e.ValueInput, cmd = e.ValueInput.Update(msg)
	}
	return e, cmd
}

func sortedVarKeys(vars map[string]string) []string {
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (e environmentsPanelState) View(active bool, width int) []string {
	title := boldStyle.Render("ENVIRONMENTS")
	if active {
		hint := "j/k: move  Enter: activate  i: edit  o: new  x: del"
		if e.SubView == envViewEdit {
			hint = "j/k: move  i: edit  o: add  x: del  Esc: back"
		}
		title = boldStyle.Foreground(activeBorderColor).Render("ENVIRONMENTS") + "  " + dimStyle.Render(hint)
	}
	lines := []string{title, dimStyle.Render(strings.Repeat("─", width))}

	if e.Status != "" {
		lines = append(lines, yellowStyle.Render("  "+e.Status))
	}
	if e.Deleting != "" {
		lines = append(lines, yellowStyle.Render(truncate("  Delete the environment "+e.Deleting+" with its variables? y / n", width)))
	}
	if e.DeletingVar != "" {
		lines = append(lines, yellowStyle.Render(truncate("  Delete the variable "+e.DeletingVar+"? y / n", width)))
	}
	if active && e.SubView == envViewEdit {
		return append(lines, e.viewVarTable(width)...)
	}
	return append(lines, e.viewList(active, width)...)
}

func (e environmentsPanelState) viewList(active bool, width int) []string {
	envs, activeIdx := e.Envs.Environments, e.Envs.ActiveIndex
	var lines []string
	for i, entry := range envs {
		cursor := "  "
		style := lipgloss.NewStyle()
		if active && i == e.Cursor {
			cursor = cyanStyle.Render("> ")
			style = cyanStyle
		}
		line := cursor + style.Render(entry.Name)
		if i == activeIdx {
			line += lipgloss.NewStyle().Foreground(color2xx).Render("  active")
		}
		lines = append(lines, line)
	}

	if active {
		if e.AddingEnv {
			lines = append(lines, cyanStyle.Render("> ")+inputView(e.NewNameInput, width-2))
		} else {
			lines = append(lines, dimStyle.Render("  [ o: new environment ]"))
		}
	}
	if len(envs) == 0 && !e.AddingEnv {
		lines = append(lines, dimStyle.Render("  no environments yet"))
	}
	return lines
}

func (e environmentsPanelState) viewVarTable(width int) []string {
	env := e.selected()
	keys := sortedVarKeys(env.Variables)

	lines := []string{
		boldStyle.Render("Variables for ") + cyanStyle.Bold(true).Render(env.Name),
		strings.Repeat(" ", 3) + dimStyle.Bold(true).Render(padRight("NAME", 24)+padRight("VALUE", 30)),
	}

	for i, k := range keys {
		isCur := i == e.VarCursor
		isEditing := e.InsertingVar && !e.IsNewVar && e.EditingKey == k
		cursor := "  "
		nameStyle := lipgloss.NewStyle()
		if isCur {
			cursor = cyanStyle.Render("> ")
			nameStyle = cyanStyle
		}
		name := k
		if isEditing && e.VarField == "key" {
			name = inputView(e.KeyInput, 23)
		}
		// Captured values come from servers.
		value := strings.ReplaceAll(request.Printable(env.Variables[k]), "\n", " ")
		if value == "" {
			value = "-"
		}
		valueStyle := lipgloss.NewStyle().Foreground(color2xx)
		if isEditing && e.VarField == "value" {
			value = inputView(e.ValueInput, width-26)
			valueStyle = lipgloss.NewStyle()
		}
		lines = append(lines, cursor+padRight(nameStyle.Render(name), 24)+padRight(valueStyle.Render(value), 30))
	}

	isCurAdd := e.VarCursor == len(keys)
	isAdding := e.InsertingVar && e.IsNewVar
	cursor := "  "
	if isCurAdd {
		cursor = cyanStyle.Render("> ")
	}
	if isAdding {
		name := inputView(e.KeyInput, 23)
		if e.VarField != "key" {
			name = cyanStyle.Render(displayOr(e.KeyInput.Value(), "-"))
		}
		value := dimStyle.Render("-")
		if e.VarField == "value" {
			value = inputView(e.ValueInput, width-26)
		}
		lines = append(lines, cursor+padRight(name, 24)+padRight(value, 30))
	} else {
		label := dimStyle.Render("[ + ]")
		if isCurAdd {
			label = cyanStyle.Render("[ o: add variable ]")
		}
		lines = append(lines, cursor+label)
	}

	return lines
}

func displayOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
