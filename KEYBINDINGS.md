# Keybindings

All keyboard shortcuts of tuiagger. Press `?` in the app for a shorter version. Keys are case-sensitive: `D` means `Shift+d`. Wherever `j` / `k` move or scroll, `↓` / `↑` work too, unless noted otherwise.

While a text field is being edited, letters are typed into it; `Enter` or `Esc` leaves it first.

- [Global](#global)
- [Left panel](#left-panel)
- [Collections](#collections)
- [Right panel](#right-panel)
- [Try it out](#try-it-out)
- [Manual request](#manual-request)
- [Parameters and headers](#parameters-and-headers)
- [Request body](#request-body)
- [Response](#response)
- [Info panel](#info-panel)
- [Dialogs and overlays](#dialogs-and-overlays)

## Global

`q` and `Esc` (cancel) work everywhere except in text fields; the others work while browsing, that is, outside of try-it-out, the request builder and overlays.

| Key | Action |
|-----|--------|
| `q` | Quit |
| `Esc` | Cancel a running request |
| `?` | Open / close the help |
| `h` / `←` | Focus the left panel |
| `l` / `→` | Focus the right panel |
| `[` | Toggle the left panel's width |
| `i` | Info panel: servers, auth, environments, settings, spec problems |
| `S` | Browse schemas |
| `H` | History of executed requests |
| `f` | Find endpoints |
| `m` | New manual request |
| `P` | New manual request from the curl command in the clipboard |
| `I` | Add OpenAPI specs as collections (paths or URLs) |
| `Ctrl+r` | Reload the spec; an imported one is downloaded again |

## Left panel

| Key | Action |
|-----|--------|
| `j` / `k` | Move down / up |
| `g` / `G` | First / last item |
| `Enter` | Expand / collapse a tag or collection |
| `c` / `x` | Collapse / expand all |
| `N` | New empty collection |
| `R` | Rename a custom tag |
| `D` | Delete a custom tag (asks first) |
| `Esc` | Clear the filter set with `f` |

Tags that come from the spec, and `default`, can't be renamed or deleted.

## Collections

With a collection selected in the left panel:

| Key | Action |
|-----|--------|
| `a` | Edit its auth |
| `V` | Edit its variables in `$EDITOR`, one `key=value` per line |
| `s` | Next server of its spec |
| `m` | New request in it |
| `Ctrl+r` | Update its spec from where it was imported |
| `R` | Rename it (also its folders) |
| `D` | Delete it with its spec and requests (asks first); also its folders |

In a project with collections, the main spec is a collapsible row too. On it, `a` opens its auth in the info panel, `s` selects the next server, `m` creates a request and `Ctrl+r` updates the spec; it can't be renamed or deleted.

## Right panel

For the selected endpoint or saved request:

| Key | Action |
|-----|--------|
| `j` / `k` | Scroll down / up |
| `g` | Scroll to the top |
| `t` | Try it out |
| `e` | Execute, using saved parameters |
| `E` | Edit the saved request |
| `D` | Delete the saved request (asks first) |
| `/` | Next response status |
| `A` | Next response content type to send as `Accept` |
| `<` / `>` | Edit the pre-request / post-response script in `$EDITOR` |

After a request was executed, the keys under [Response](#response) work as well.

## Try it out

After a request, the panel shows the response. `k` or `j` leads back to the form, `g` to its top, and `J` / `K` to the response again. This also applies to manual requests.

| Key | Action |
|-----|--------|
| `e` | Execute |
| `p` | Edit the path |
| `m` | Next HTTP method |
| `A` | Next `Accept` content type |
| `g` | Back to the top |
| `r` | Reset everything changed for this endpoint (asks first) |
| `<` / `>` | Edit the pre-request / post-response script |
| `Esc` | Back to browsing |

## Manual request

| Key | Action |
|-----|--------|
| `e` | Execute |
| `p` | Edit the path |
| `m` | Next HTTP method |
| `a` | Edit this request's auth |
| `P` | Replace the draft with the curl command in the clipboard |
| `g` | Back to the top |
| `s` | Save |
| `D` | Delete the saved request being edited (asks first) |
| `<` / `>` | Edit the pre-request / post-response script |
| `Esc` | Close; an unsaved draft is lost |

## Parameters and headers

Try-it-out and the request builder share these. `k` on the first parameter moves up to the headers, `j` after the last one moves down to the body. Both stop at the ends: `k` on the first header shows the top of the page.

| Key | Action |
|-----|--------|
| `j` / `k` | Next / previous row |
| `i` | Edit the value, or add a row on the last one |
| `←` / `→` | While editing: previous / next enum value |
| `d` | Enable / disable |
| `x` | Delete a row you added |
| `c` | Switch a parameter you added between query and path |
| `Tab` | While editing a row you added: switch between name and value. In the headers: back to the parameters |
| `Enter` | While editing: confirm |
| `Esc` | While editing: discard a row you added, keep the value of a documented parameter. In the headers: back to the parameters |

## Request body

With the body focused:

| Key | Action |
|-----|--------|
| `i` | Edit; an empty body is filled with generated data if the spec describes it |
| `Ctrl+e` | Edit in `$EDITOR` |
| `c` | Next content type |
| `x` | Next documented example, then generated data (try-it-out only) |
| `e` | Execute (try-it-out only; in the request builder, leave the body first) |
| `j` / `k` | Scroll down / up; `k` at the top goes back to the parameters |
| `Esc` | Finish editing. Otherwise: exit try-it-out, or leave the body in the request builder |

`field=@path` attaches a file to a multipart body, `@path` sends a file as a binary body.

## Response

| Key | Action |
|-----|--------|
| `\` | Switch between request and response |
| `J` / `K` | Move down / up |
| `g` / `G` | Top / bottom |
| `v` | Start / stop selecting lines; `j` / `k` then work like `J` / `K` |
| `y` | Copy the selection, or the whole body |
| `F` | Find text; a query starting with `.` or `$` is a JSON path that filters the body |
| `n` / `N` | Next / previous match |
| `=` | Store the value under the cursor in a variable, now and after every run |
| `C` | Copy the curl command |
| `$` | Write the curl command for sh / PowerShell / cmd |
| `w` | Save the body to a file in the current directory |
| `Esc` | Stop selecting, then clear the filter |

## Info panel

Servers, auth schemes and problems are listed for every spec of the project. The panel opens at the one selected in the left panel.

| Key | Action |
|-----|--------|
| `Tab` | Next section |
| `j` / `k` | Next / previous item |
| `Enter` | Select a server, edit a credential, activate an environment, change a setting |
| `o` | Get an OAuth token (auth section, OAuth2 and OpenID Connect schemes) |
| `i` / `Esc` | Close |

### Environments

| Key | Action |
|-----|--------|
| `n` | New environment |
| `e` | Edit the selected environment's variables |
| `x` | Delete the environment (asks first) |

While editing variables:

| Key | Action |
|-----|--------|
| `i` | Edit the variable, or add one on the last row |
| `x` | Delete the variable |
| `Tab` | While typing: switch between name and value |
| `Enter` | While typing: save |
| `Esc` | Back to the list of environments |

## Dialogs and overlays

### Find endpoints (`f`)

| Key | Action |
|-----|--------|
| `↓` / `↑` | Move through the results while typing |
| `Enter` | Keep the filter and go to the list |
| `Esc` | Clear the filter |

### History (`H`)

| Key | Action |
|-----|--------|
| `j` / `k` | Next / previous request |
| `g` / `G` | First / last |
| `Enter` | Open in the request builder |
| `x` | Remove from the history |
| `H` / `Esc` | Close |

### Schemas (`S`)

| Key | Action |
|-----|--------|
| `j` / `k` | Next / previous schema |
| `g` / `G` | First / last |
| `J` / `K` | Scroll the definition |
| `f` | Filter by name |
| `S` / `Esc` | Close |

### Save request (`s`)

| Key | Action |
|-----|--------|
| `Tab` | Next field: name, collection (if there are any), tag or folder |
| `←` / `→` | Choose a collection, tag or folder; `→` after the last tag creates one |
| `Enter` | Next field; saves on the last one |
| `Esc` | Cancel |

### Auth form (`a`)

| Key | Action |
|-----|--------|
| `Tab` / `Shift+Tab`, `↓` / `↑` | Next / previous field |
| `←` / `→` | Choose the auth type, or where an API key is sent |
| `Enter` | Save |
| `Esc` | Cancel |

### OAuth token form (`o`)

| Key | Action |
|-----|--------|
| `Tab` / `Shift+Tab`, `↓` / `↑` | Next / previous field |
| `Ctrl+n` | Next flow |
| `Enter` | Request the token |
| `Esc` | Cancel |

### Confirmations

`y` confirms, `n` or `Esc` cancels.
