# Keybindings

All keyboard shortcuts of tuiagger. Press `?` in the app for a shorter version. Keys are case-sensitive: `A` means `Shift+a`.

- [How the keys work](#how-the-keys-work)
- [Browsing](#browsing)
- [Response](#response)
- [Try it out and manual requests](#try-it-out-and-manual-requests)
- [Info panel](#info-panel)
- [Dialogs and overlays](#dialogs-and-overlays)

## How the keys work

As in nvim, letters are commands until you start typing:

- **Normal mode** is where you always are first. A key acts on the focused panel, and does nothing if it has no meaning there.
- **`i` or `a`** edits the selected thing, with the cursor at the start (`i`) or the end (`a`) of the value. The status bar shows `-- INSERT --`, and letters are typed.
- **`Esc` or `Enter`** ends that and keeps what you typed. In a request body, `Enter` is a new line.

Dialogs and one-line questions (save, auth, names, find) are different in one point: there `Esc` cancels.

These keys mean the same everywhere:

| Key | Action |
|-----|--------|
| `j` / `k`, `↓` / `↑` | Next / previous, or scroll |
| `g` / `G` | First / last, or top / bottom |
| `i` / `a` | Edit |
| `o` | Add an item to the list: a parameter, header, variable, environment or collection |
| `x` | Delete. Asks first, except for rows of a form you haven't saved |
| `Space` | Enable / disable |
| `c` | Change the type |
| `/`, then `n` / `N` | Find in the focused panel, next / previous match |
| `Tab` | Next section, field or tab |
| `Enter` | Open, select, confirm |
| `e` | Execute |
| `A` | Auth |
| `Esc` | Back, close, or cancel a running request |
| `q` | Quit |

While typing: arrows, `Home` / `End`, `Ctrl+←` / `Ctrl+→` (a word), `Backspace`, `Delete`, `Ctrl+w` (delete a word), `Ctrl+u` (delete everything before the cursor). A long value scrolls in its field.

## Browsing

In both panels:

| Key | Action |
|-----|--------|
| `h` / `l`, `←` / `→` | Focus the left / right panel |
| `,` | Info panel: servers, auth, environments, settings, spec problems |
| `t` | Try out the selected endpoint |
| `e` | Execute the selected endpoint or request, using saved parameters; moves to the right panel |
| `i` / `a` | Edit the selected saved request |
| `A` | Edit the selected collection's auth |
| `V` | Edit the selected collection's variables in `$EDITOR`, one `key=value` per line. See [VARIABLES.md](VARIABLES.md) |
| `m` | New manual request, in the selected collection |
| `P` | New manual request from the curl command in the clipboard |
| `I` | Add OpenAPI specs as collections (paths or URLs) |
| `S` | Browse schemas |
| `H` | History of executed requests |
| `Ctrl+r` | Reload the spec; an imported one is downloaded again |
| `[` | Toggle the left panel's width |
| `?` | Open / close the help |

### Left panel

| Key | Action |
|-----|--------|
| `Enter` | Expand / collapse a tag or collection |
| `-` / `+` | Collapse / expand all |
| `/` | Find endpoints; `Esc` clears the filter |
| `o` | New empty collection |
| `x` | Delete a saved request, custom tag, folder, or a collection with its spec and requests |
| `R` | Rename a custom tag, folder or collection |

Tags that come from the spec, and `default`, can't be renamed or deleted. A project with a single spec lists its tags directly, without a row for the collection; its servers and credentials are in the info panel (`,`).

### Right panel

| Key | Action |
|-----|--------|
| `j` / `k`, `g` / `G` | Scroll |
| `Tab` | Next documented response status |
| `T` | Next response content type to send as `Accept` |
| `<` / `>` | Edit the pre-request / post-response script in `$EDITOR` |

After a request was executed, the keys of the response work as well.

## Response

In the right panel, in try-it-out and in the request builder:

| Key | Action |
|-----|--------|
| `J` / `K` | Move down / up |
| `g` / `G` | Top / bottom |
| `v` | Start / stop selecting lines; `j` / `k` then work like `J` / `K` |
| `y` | Copy the selection, or the whole body |
| `Y` | Copy the curl command |
| `$` | Write the curl command for sh / PowerShell / cmd |
| `/` | Find text; a query starting with `.` or `$` is a JSON path that filters the body |
| `n` / `N` | Next / previous match |
| `=` | Store the value under the cursor in a variable, now and after every run |
| `w` | Save the body to a file in the current directory |
| `\` | Switch between request and response |
| `Esc` | Stop selecting, then clear the filter |

## Try it out and manual requests

Both are forms with the sections HEADERS, PARAMETERS and BODY. `j` after the last row goes to the next section, `k` before the first one to the previous. The focused section has its own keys; these work in all of them:

| Key | Action |
|-----|--------|
| `e` | Execute |
| `p` | Edit the path |
| `m` | Next HTTP method |
| `<` / `>` | Edit the pre-request / post-response script |
| `g` | Back to the top |
| `T` | Try it out: next `Accept` content type |
| `r` | Try it out: reset everything changed for this endpoint (asks first) |
| `s` | Manual request: save |
| `A` | Manual request: edit its auth |
| `P` | Manual request: replace the draft with the curl command in the clipboard |
| `Esc` | Leave the section, then the form; an unsaved manual draft is lost |

After a request, the panel shows the response. `k` or `j` leads back to the form, and `J` / `K` to the response again.

### Parameters and headers

| Key | Action |
|-----|--------|
| `i` / `a` | Edit the value, or add a row on the last one |
| `o` | Add a row |
| `Space` | Enable / disable |
| `x` | Delete a row you added |
| `c` | Switch a parameter you added between query and path |
| `Tab` | While typing: switch between name and value. In the headers: to the parameters |
| `←` / `→` | While typing: previous / next enum value |

A new row without a name is dropped.

### Body

| Key | Action |
|-----|--------|
| `i` / `a` | Edit; an empty body is filled with generated data if the spec describes it |
| `E` | Edit in `$EDITOR` |
| `c` | Next content type |
| `n` | Next documented example, then generated data (try-it-out only) |
| `j` / `k` | Scroll down / up; `k` at the top goes back to the parameters |
| `Esc` | Back to the parameters |

`field=@path` attaches a file to a multipart body, `@path` sends a file as a binary body.

## Info panel

Opened with `,`. Servers, auth schemes and problems are listed for every spec of the project, starting at the one selected in the left panel.

| Key | Action |
|-----|--------|
| `j` / `k`, `g` / `G` | Move through all sections as one list |
| `Tab` / `Shift+Tab` | Jump to the next / previous section |
| `Enter` | Servers: select. Environments: activate |
| `i` / `a` | Servers: edit one you added. Auth: edit the credential. Environments: open the variables. Settings: change |
| `t` | Auth: get an OAuth token (OAuth2 and OpenID Connect schemes) |
| `o` | Servers: add one to the spec of the selected row, and select it. Environments: add one |
| `x` | Servers: delete one you added. Auth: clear the credential. Environments: delete |
| `Space` | Settings: switch on / off |
| `,` / `Esc` | Close |

A server URL may contain variables: `https://{environment}.example.com` or `http://localhost:{{port}}`.

In the variables of an environment, `i` / `a`, `o` and `x` edit, add and delete a variable, `Tab` switches between name and value while typing, and `Esc` leads back to the environments.

## Dialogs and overlays

| Where | Key | Action |
|-------|-----|--------|
| Find endpoints (`/`) | `↓` / `↑` | Move through the results while typing |
| | `Enter` / `Esc` | Keep / clear the filter |
| History (`H`) | `Enter` | Open in the request builder |
| | `x` | Delete from the history |
| Schemas (`S`) | `J` / `K` | Scroll the definition |
| | `/` | Filter by name |
| Save request (`s`) | `Tab` / `Enter` | Next field; `Enter` saves on the last one |
| | `←` / `→` | Choose a collection, tag or folder; `→` after the last tag creates one |
| Auth (`A`) and token (`t`) forms | `Tab` / `Shift+Tab`, `↓` / `↑` | Next / previous field |
| | `←` / `→` | Choose the auth type, or where an API key is sent |
| | `Ctrl+n` | Next OAuth flow |
| | `Enter` | Save, or request the token |
| Questions | `y` / `n` | Yes / no |

`Esc` closes or cancels each of them.
