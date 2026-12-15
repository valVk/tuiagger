# Tuiagger - TUI Swagger/OpenAPI Documentation Viewer

A terminal-based user interface for viewing and interacting with OpenAPI/Swagger documentation.

## Project Overview

Tuiagger is a CLI application that renders OpenAPI specifications in an interactive terminal interface. It uses a two-panel layout optimized for terminal navigation, with tag-based grouping, a fully functional "Try it out" feature, environments, auth, and a manual request builder.

## Tech Stack

### Core Framework
- **Bubbletea** (`github.com/charmbracelet/bubbletea`) - Elm-architecture TUI framework
- **Lipgloss** - terminal styling
- **Bubbles** - text input / textarea components

### OpenAPI Parsing
- **pb33f/libopenapi** - Parse OpenAPI specs (3.0.x, 3.1.x, 3.2.x); Swagger 2.0 is converted to 3.0 first

### Test Data Generation
- **gofakeit** - Realistic test data via `{{fake.*}}` interpolation

### Scripting
- **dop251/goja** - Pure-Go JavaScript engine for pre-request / post-response scripts

### HTTP Client
- **Native net/http** - For "Try it out" API execution

## Project Structure

```
tuiagger/
├── cmd/
│   └── tuiagger/
│       ├── main.go                    # Entry point, CLI argument handling, TUI launch
│       └── commands.go                # import / init / run / validate subcommands
├── internal/
│   ├── tui/
│   │   ├── model.go                   # Root Model, Update, chrome guards + Mode dispatch
│   │   ├── view.go                    # Root View, two-panel layout, shared render helpers
│   │   ├── colors.go                  # HTTP method / status color mapping
│   │   ├── jsoncolor.go               # Hand-rolled JSON/schema-outline syntax highlighting
│   │   ├── flatlist.go                # Left-panel tag/endpoint/saved-request data model
│   │   ├── leftpanel.go               # Left panel: key handling + render
│   │   ├── browse.go                  # Browse mode: key handling + render
│   │   ├── tryit_state.go             # Try-it-out: state struct, enter/exit, scaffoldFor
│   │   ├── tryit_keys.go              # Try-it-out: key handling
│   │   ├── tryit_render.go            # Try-it-out: rendering
│   │   ├── tryit_execute.go           # Try-it-out: request execution
│   │   ├── manual_state.go            # Manual builder: state struct, enter/exit
│   │   ├── manual_keys.go             # Manual builder: key handling
│   │   ├── manual_render.go           # Manual builder: rendering
│   │   ├── manual_execute.go          # Manual builder: request execution
│   │   ├── contenttype.go             # contentTypeCycle — shared content-type cycling (tryit + manual)
│   │   ├── bodybox.go                 # Shared BODY box render (tryit + manual)
│   │   ├── execute.go                 # start/cancel a runner.Request, apply its result, response ownership, Accept
│   │   ├── formscroll.go              # Moving between a form and its response (tryit + manual)
│   │   ├── headertable.go             # Shared HEADERS table sub-widget (tryit + manual)
│   │   ├── paramtable.go              # Shared custom/add-new PARAMETERS row sub-widget
│   │   ├── responseviewer.go          # Response body + tests/console + curl viewer (visual select/yank)
│   │   ├── viewerkeys.go              # Viewer keys shared by all modes: find/filter, captures, scripts
│   │   ├── history.go                 # History overlay (H)
│   │   ├── collections.go             # Collections: details, auth, variables, server, new/rename, import prompt
│   │   ├── authform.go                # Manual builder: per-request auth form (a)
│   │   ├── curlpaste.go               # Manual builder: request from a curl command (P)
│   │   ├── markdown.go                # Markdown/HTML descriptions -> styled, wrapped lines
│   │   ├── specgroups.go              # Servers, auth schemes and problems of all specs of the project
│   │   ├── infopopup.go               # Info popup: thin parent, section dispatch
│   │   ├── infopopup_servers.go       # Info popup: SERVERS section
│   │   ├── infopopup_auth.go          # Info popup: AUTH section
│   │   ├── infopopup_env.go           # Info popup: ENVIRONMENTS section
│   │   ├── infopopup_settings.go      # Info popup: SETTINGS and SPEC PROBLEMS sections
│   │   ├── savedialog.go              # Save dialog for manual requests
│   │   ├── renametag.go               # Rename-tag overlay
│   │   ├── search.go                  # Left-panel filter (f), rebuildFlatList
│   │   ├── schemabrowser.go           # Schemas overlay (S)
│   │   ├── oauthform.go               # "Get token" form inside the AUTH section
│   │   ├── editor.go                  # Edit body in $EDITOR (Ctrl+e)
│   │   ├── saveresponse.go            # Save response body to a file (w)
│   │   └── help.go                    # Interactive keyboard shortcut cheatsheet
│   ├── bodyformat/
│   │   └── bodyformat.go              # Encode/WireEncode — JSON/form-urlencoded/XML body serialization
│   ├── jsonpath/
│   │   └── jsonpath.go                # $.a[0].b lookup, path of a line in indented JSON
│   ├── runner/
│   │   ├── runner.go                  # Runs one request: env, auth, scripts, captures, history entry (no TUI)
│   │   ├── fetch.go                   # Fetches and parses a spec to import
│   │   ├── script.go                  # goja sandbox: limits, host functions
│   │   └── prelude.js                 # pm.* API on top of the host functions
│   ├── openapi/
│   │   ├── lint.go                    # Spec problems
│   │   ├── parser.go                  # Spec loading, external $ref policy, endpoint/tag extraction
│   │   ├── convert.go                 # libopenapi model -> plain types (shared schema graph)
│   │   ├── swagger2.go                # Swagger 2.0 -> OpenAPI 3.0 conversion
│   │   ├── server.go                  # Relative server URLs, {variable} substitution
│   │   ├── flatten.go                 # allOf merging, nullable oneOf/anyOf
│   │   ├── format.go                  # Schema outline rendering (bounded)
│   │   ├── schema.go                  # HTML -> plain text
│   │   └── scaffold_fake.go           # Auto-generate request body from schema
│   ├── request/
│   │   ├── builder.go                 # Build full request from spec + overrides
│   │   ├── collector.go               # Collect/merge parameters from spec
│   │   ├── paramstyle.go              # style/explode serialization, parameter validation
│   │   ├── auth.go                    # Security requirement selection, credential injection
│   │   ├── body.go                    # Wire encoding: multipart, binary, @file references
│   │   ├── oauth.go                   # OAuth2 / OpenID token requests (PKCE, callback server)
│   │   ├── curl.go                    # Curl command generation (sh / PowerShell / cmd)
│   │   ├── curlparse.go               # Curl command -> request
│   │   ├── bodyvars.go                # {{env}} in bodies, without letting values add fields or files
│   │   ├── executor.go                # HTTP request execution
│   │   ├── fake.go                    # {{fake.name(args)}} via the gofakeit lookup
│   │   ├── interpolate.go             # {{env}} variable interpolation
│   │   ├── urlbuilder.go              # URL construction with params
│   │   └── client.go                  # HTTPClient interface, client from settings (proxy, TLS, timeout)
│   └── storage/
│       ├── collection.go              # Collection name -> spec path resolution, creating collections
│       ├── collections.go             # Collections of a project: CRUD, importing their specs
│       ├── persistence.go             # Atomic file I/O for all stored data
│       ├── lock.go                    # Lock between tuiagger processes (lock_unix.go, lock_windows.go)
│       └── types.go                   # Override/saved-request/auth/env types
├── scripts/
│   ├── bump.sh                        # Tags and pushes the next version (task bump:major, bump:minor, bump:patch)
│   └── smoke_test.py                  # Unattended pty-driven smoke test (task smoke-auto)
├── go.mod
├── KEYBINDINGS.md                     # Every keyboard shortcut, for users
├── VARIABLES.md                       # Variables, interpolation and random data, for users
└── CLAUDE.md
```

## UI Layout - Two-Panel Design

```
┌─────────────────────────────────────────────────────────────────────────────┐
│  Swagger Petstore v3.0                    Server: [petstore3.swagger.io ▼]  │
├────────────────────────────┬────────────────────────────────────────────────┤
│  ENDPOINTS                 │  GET /pet/findByStatus                         │
│                            │  Find Pets by status                           │
│  ▼ pet (8)                 ├────────────────────────────────────────────────┤
│    PUT    /pet             │                                                │
│    POST   /pet             │  Multiple status values can be provided with   │
│  > GET    /pet/findByStat  │  comma separated strings                       │
│    GET    /pet/findByTags  │                                                │
│    GET    /pet/{petId}     │  PARAMETERS                                    │
│    POST   /pet/{petId}     │  ┌────────────────────────────────────────────┐│
│    DELETE /pet/{petId}     │  │ status * (query)              string       ││
│    POST   /pet/{petId}/..  │  │ Status values for filter                   ││
│                            │  │ Enum: available | pending | sold           ││
│  ▶ store (4)               │  └────────────────────────────────────────────┘│
│                            │                                                │
│  ▶ user (8)                │  RESPONSES                                     │
│                            │  ┌──────┬─────────────────────────────────────┐│
│                            │  │ 200  │ successful operation                ││
│                            │  │ 400  │ Invalid status value                ││
│                            │  └──────┴─────────────────────────────────────┘│
│                            │                          [ Try it out (t) ]    │
├────────────────────────────┴────────────────────────────────────────────────┤
│  q:quit  i:info  ?:help  Ctrl+r:reload          h/l:panels  j/k:scroll     │
└─────────────────────────────────────────────────────────────────────────────┘
```

### Layout Principles

1. **Left Panel** - 30% width, scrollable list of tags/endpoints
2. **Right Panel** - 70% width, selected endpoint details or manual request builder
3. **Panel Navigation** - `h`/`l` switch focus, active panel has highlighted border
4. **Overlays** - InfoPopup (`i`) and HelpPopup (`?`) render over both panels

## Keyboard Shortcuts

`KEYBINDINGS.md` is the full user-facing list; update it, this section and `help.go` together.

```
Global:
  q             - Quit
  Ctrl+r        - Reload spec (imported collections: update from the source)
  i             - Toggle info panel (servers / auth / environments / settings / problems)
  H             - History of executed requests (Enter opens one in the builder, x removes it)
  Esc           - Cancel a running request
  ?             - Toggle help cheatsheet
  [             - Toggle left panel width
  S             - Browse component schemas

Panel Navigation:
  h / Left      - Focus left panel
  l / Right     - Focus right panel

Left Panel:
  j / k         - Move down / up
  Enter         - Expand/collapse tag
  g / G         - First / last item
  c / x         - Collapse / expand all tags
  f             - Find endpoints (every word must match; Enter keeps the filter, Esc clears it)
  N             - New empty collection
  R             - Rename tag (custom tags only)
  D             - Delete tag, with confirm if non-empty (custom tags only)

Collections (a collection selected in the left panel):
  I             - Add OpenAPI specs: paths or URLs separated by spaces (anywhere in browse)
  a             - Edit the collection's auth
  V             - Edit its variables in $EDITOR, one key=value per line
  s             - Next server of its spec
  Ctrl+r        - Update its spec from the source
  R / D         - Rename / delete it with its spec and requests (asks first); also on its folders
  m             - New request in it

Right Panel (browse):
  j / k         - Scroll content
  g             - Scroll to top
  t             - Enter try-it-out mode
  e             - Quick execute (reuses saved overrides)
  m             - Open manual request builder
  E             - Edit selected saved request
  D             - Delete selected saved request (asks first)
  P             - New manual request from the curl command in the clipboard
  \             - Toggle request / response tab
  /             - Cycle response status tabs
  A             - Cycle the response content type sent as Accept (also in try-it-out)
  < / >         - Edit the pre-request / post-response script in $EDITOR (all modes)

Try It Out:
  e             - Execute request
  p             - Edit path override
  m             - Cycle HTTP method
  r             - Reset overrides
  g             - Back to the top (also in the manual builder)
  j / k         - After a request: back from the response to the form; J / K show the response again
  Esc           - Exit try-it-out
  k (at first PARAMETERS row) - Focus the HEADERS section
  j (past last param) - Focus the BODY section
  i (body focused)     - Edit body (scaffolds realistic data if empty)
  c (body focused)     - Cycle the request body's content type (json / form / xml)
  x (body focused)     - Cycle documented examples, then schema-generated data
  Ctrl+e (body focused) - Edit body in $EDITOR (also in the manual builder)
  k / Esc (body focused) - Back to parameters / exit try-it-out

Parameters / Headers:
  j / k         - Navigate rows
  i             - Edit value
  Left / Right  - Cycle enum values
  d             - Toggle enable / disable
  x             - Delete custom row
  c             - Cycle param type (query / path)
  Tab           - Move to next section

Response Body (browse, try-it-out and manual builder):
  J / K         - Scroll down / up
  j / k         - Also work as J/K while a visual selection is active
  g / G         - Jump to top / bottom
  v             - Toggle visual selection mode
  y             - Yank selection (or full body) to clipboard
  F             - Find text; a query starting with . or $ is a JSON path that filters the body
  n / N         - Next / previous match
  =             - Store the value under the cursor in an environment variable, now and after
                  every run (empty name: stop)
  C             - Yank the generated curl command to clipboard
  $             - Write the curl command for sh / PowerShell / cmd
  w             - Save the raw body to tuiagger-response-<time>.<ext> in cwd
  Esc           - Cancel visual mode, then the filter

Info Panel (i):
  Tab           - Switch section (Servers / Auth / Environments / Settings / Spec problems)
  j / k         - Navigate items
  Enter         - Select server / edit credential / activate environment
  o             - Get an OAuth token (AUTH section, oauth2 / openIdConnect schemes)
  Esc           - Close panel

Environments:
  n             - New environment
  e             - Edit variables
  x             - Delete environment (asks first)
  i             - Add / edit variable
  Esc           - Back to environment list

Manual Request (m):
  p             - Edit path
  m             - Cycle HTTP method
  a             - Edit this request's auth (inherit / none / bearer / basic / apikey / a spec scheme)
  P             - Replace the draft with the curl command in the clipboard
  e             - Execute request
  s             - Save request (opens name/tag dialog)
  D             - Delete request, asks first (only while editing a saved request via 'E')
  Esc           - Close (discards an unsaved draft)
  k (at first PARAMETERS row) - Focus the HEADERS section
  j (past last PARAMETERS row, write methods only) - Focus the BODY section
  c (body focused)     - Cycle the request body's content type (json / form / xml)
  (row editing inside PARAMETERS/HEADERS follows the Parameters / Headers
  table above: j/k move, i edit/add, x delete, d toggle enable, c cycle
  query/path type — PARAMETERS only, HEADERS entries are always type
  "header")

Save Dialog (s):
  Tab           - Switch field (name / tag)
  Left / Right  - Cycle existing tags / create a new one
  Enter         - Confirm field, then save
  Esc           - Cancel (back to the builder, back out of new-tag entry)
```

## Features

### Try It Out
- Press `t` on any endpoint to enter edit mode
- Fill in path, query, header parameters; the request body auto-fills with realistic generated data and is fully editable (`j` past the last parameter row to focus it, `i` to edit)
- When an endpoint declares more than one request body content type, cycle between them with `c` while BODY is focused — the body is re-scaffolded and the `Content-Type` header sent on execute follows the selected tab
- `application/x-www-form-urlencoded` bodies are shown/edited as plain `key=value` lines (one field per line, unescaped; a plain array repeats its key, e.g. `tags=a` / `tags=b`), not the actual percent-encoded wire text — percent-encoding happens once, automatically, right before the request is sent
- Press `e` to execute; view response with status, headers, body, and curl command
- Parameter values, body, and the selected content type persist per-endpoint as overrides in `.tuiagger/overrides.json`

### Manual Request Builder
- Press `m` to create custom requests not defined in the spec
- Cycle the request body's content type (JSON / form-urlencoded / XML / multipart / octet-stream) with `c` while BODY is focused — no spec to read declared types from, so this is always the same fixed list
- Assign to existing or new custom tags, or leave untagged (goes to the `default` tag)
- Save for reuse (stored in `.tuiagger/saved-requests.json`)
- Saved requests appear with `*` in the left panel
- Custom tags can be renamed (`R`) or deleted (`D`, with confirmation) from the left panel; spec-derived tags and `default` are read-only

### Environments
- Create named variable sets (e.g. `dev`, `staging`, `prod`) in the info panel
- Reference variables with `{{variableName}}` in parameter values, headers, and bodies
- Also usable in paths, server URLs and credentials
- A variable named like a server `{variable}` overrides its default
- `baseUrl` supplies the host when the spec's server URL is relative and the spec was loaded from disk
- Active environment shown in the header bar
- Stored per-collection in `environments.json`

### Auth
- Configure Bearer token, Basic auth (`user:password`), API key (header / query / cookie) or an OAuth2 token in the info panel (`i` → Auth)
- `o` requests a token: client credentials, password, authorization code with PKCE (redirect URL `http://127.0.0.1:8765/callback`), or OpenID Connect discovery. The implicit flow needs a pasted token
- Schemes required together are all applied; `security: []` operations get no credentials
- Applied automatically to executed requests
- Stored per-collection in `auth.json` (all data files are mode 0600)

### Captures and scripts
- `=` in the response viewer stores a JSON value in the active environment after every run of that request
- Scripts are JavaScript with a `pm` object: `pm.environment` / `pm.variables` / `pm.request` (mutable before sending) / `pm.response` / `pm.test` / `pm.expect` / `console.log`.
- Order: pre-request script, interpolation, request, captures, post-response script. A failing pre-request script stops the request
- Scripts have 2 seconds and no file or network access, and can't add file references to a body
- Both belong to the endpoint's override or the saved request; results show under TESTS and CONSOLE

### Collections in a project
- One project (`~/.tuiagger/<name>`) is an array of collections (`storage.Collection`, in `saved-requests.json`). Each has its own OpenAPI spec (none for one created with `N`), auth, variables, selected server and saved requests. Don't treat any of them as the "main" one in the UI
- The spec in the project's directory itself (the first import, or one copied there by hand) is the collection with the id ""; `Store.listSpecFile` adds it to the array on load. Specs of the others are `specs/<id>.spec`. It can be deleted like any other, then `CollectionConfig.Source` is "" and `Model.Spec` is empty. While it is the only collection, its tags are at the top level (`Model.grouped`)
- `CollectionID` on `ParsedEndpoint`, `ManualRequestState` and `CustomTag` links them to a collection. Overrides of a collection's endpoints are keyed by `storage.CollectionPath`
- Auth order: the request's own, its collection's (`a`), then the schemes its spec asks for, with the credentials from the info panel. `none` ends the search. Operations with `security: []` don't get the collection's auth. A collection's auth is never copied into requests or history
- Every spec has its own credentials, in `auth.json` under `storage.CollectionPath(id, scheme)`. A missing one is replaced by that of the collection "" for the same scheme, but only if the request goes to that one's selected server, resolved with its own variables (`Request.resolveSchemes`; `Model.credentialNote` describes the same choice)
- The info panel's SERVERS, AUTH and SPEC PROBLEMS list all specs (`specgroups.go`); environments and settings belong to the project
- Variables: the collection's win over the active environment's (`runner.MergeVariables`). Captures and scripts write where it takes effect: to the collection if it has the variable already, else to the active environment, else to the collection (`runner.StoreVariables`)
- Importing the same source again replaces the spec and nothing else
- All stored formats are our own; there is no compatibility with other tools to keep

### Credentials and other hosts
- A request with an absolute URL to a host other than the selected server doesn't get the spec's credentials; give it or its collection its own auth (`a`)

### Settings
- Per collection, in the info panel: timeout, redirects, proxy, TLS verification, CA certificate, client certificate
- Invalid settings make requests fail instead of falling back to defaults (`request.ClientFor`)

### Random Data
- `{{fake.email}}`, `{{fake.number(1,10)}}`: any gofakeit function by its lookup name, except those in `notFake` (`request/fake.go`). Filled in together with variables, so it works in their values too. A wrong call fails the request (`CheckFake`)
- gofakeit's own templates aren't used: they fail on any unknown `{{name}}`, and a spec could bring loops
- A variable's value refers to another one as `{{name}}`; without braces it is text. `VARIABLES.md` is the user documentation, its claims and examples are tested in `variables_doc_test.go`
- Body scaffolding auto-generates realistic values from the response schema

### External Editor
- Edit request body in `$EDITOR` (falls back to `vi`)
- `Ctrl+e` while BODY is focused; `$EDITOR` may include arguments (`code --wait`)
- Temp file named `tuiagger-body-<random>.json` (or `.xml` / `.txt`), removed afterwards

### File Uploads
- `multipart/form-data`: `name=value` lines, `name=@path` attaches a file; `application/octet-stream` and other binary types: a single `@path`
- `\@` sends a literal leading `@`. Values scaffolded from the spec are escaped this way, so a spec can never attach a local file — keep that property when touching `bodyformat.Encode`

### Response Viewer
- Visual selection mode (`v`) to select lines, `y` to yank to clipboard
- `C` yanks the generated curl command to clipboard, independent of the current tab/selection
- Scroll large bodies with `J`/`K`

### Method Badge Colors

| Method  | Color   |
|---------|---------|
| GET     | Blue    |
| POST    | Green   |
| PUT     | Yellow  |
| DELETE  | Red     |
| PATCH   | Cyan    |
| HEAD    | Magenta |
| OPTIONS | Gray    |

## CLI Usage

```bash
tuiagger <collection>                                      # ~/.tuiagger/<collection>/
tuiagger <spec-path-or-url>                                # local file or URL
tuiagger import <name> <file-or-url>... [--force]          # save a spec, add further ones as collections
tuiagger init <name>                                       # create an empty collection
tuiagger run <collection> [filter] [--env <name>] [--bail] # run saved requests, exit 1 on failure
tuiagger validate <collection-or-spec>                     # list spec problems, exit 1 if any
tuiagger --list                                            # list collections
tuiagger --help
tuiagger --version

# Examples
tuiagger PetStore
tuiagger ./openapi.json
tuiagger https://petstore3.swagger.io/api/v3/openapi.json
```

## Collections

Stored in `~/.tuiagger/<name>/`. Each directory holds an OpenAPI spec plus per-collection data files written by the app:

```
~/.tuiagger/MyAPI/
├── openapi.json          # the spec
├── collection.json       # where it was imported from (tuiagger import)
├── overrides.json        # saved try-it-out parameter values
├── saved-requests.json   # manual requests and collections
├── specs/                # the collections' specs
├── auth.json             # auth credentials
├── environments.json     # named environment variable sets
├── history.json          # last 100 executed requests, without stored credentials
└── settings.json         # timeout, proxy, TLS
```

```bash
tuiagger import MyAPI https://example.com/openapi.json   # or copy a spec into the directory
tuiagger MyAPI
```

An imported collection opens from its local copy, with relative servers and `$ref`s resolved against the source; `Ctrl+r` downloads it again. `--force` replaces only the spec (the old one is kept as `*.bak`). Further specs can be added at any time, see "Collections in a project".

## Persistence

All state is written to the collection directory (or `.tuiagger/` in cwd for non-collection loads). Writes are atomic (write to `.tmp` then rename) to avoid corruption.

Several tuiagger processes can use a collection at once: every change is a load-change-write under an OS lock on the directory's `.lock` file (`storage.update`). Never load, change and save in separate steps. A save that can't get the lock within 2 seconds returns an error, which the UI must show. Environments are changed by name, not by position.

## Services / DI

`internal/request` defines an `HttpClient` interface. The production adapter uses native `net/http`. This seam exists to allow the HTTP layer to be swapped (e.g. for tests) without touching request logic.

`internal/runner` runs a request with everything around it and knows nothing about the TUI: `Update` starts it through `Model.start` and applies the returned environment changes and history entry; `tuiagger run` calls it directly.

## Test Data

```
https://petstore3.swagger.io/api/v3/openapi.json
```

## Scope

**In Scope:**
- JSON and YAML OpenAPI specs (3.0.x, 3.1.x, 3.2.x) and Swagger 2.0, external `$ref`s
- Path, query, header, cookie parameters with style/explode and validation
- Request bodies: JSON, `application/x-www-form-urlencoded`, XML, multipart and binary uploads (scaffolding, editing, and sending); response bodies stay a read-only display, format-agnostic
- Manual request builder with save/edit/delete
- Environments with variable interpolation
- Auth (Bearer, Basic, API key, OAuth2 / OpenID Connect)
- Random data in parameter values and bodies
- Body scaffolding from schema
- External editor (`$EDITOR`) for request bodies
- Local persistence per collection
- Request history, captures, pre/post scripts, curl import, several specs per project, headless runs
- Spec linting

**Planned:**
- Postman import and export as a separate module (`internal/postman`): it converts between Postman's collection / environment files and our own `storage` types. Only the CLI and the import prompt call it; `storage`, `runner`, scripts and stored formats must not know about Postman

**Out of Scope:**
- WebSocket / streaming responses
