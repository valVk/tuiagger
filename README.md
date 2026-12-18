# TUIagger

> Pronounced **"TOO-ee-agger"** — TUI ("tooey") + agger (from sw**agger**).

A terminal-based UI for viewing and interacting with OpenAPI/Swagger documentation. Navigate endpoints, execute requests, and manage API collections — all without leaving the terminal.

Site: [valvk.github.io/tuiagger](https://valvk.github.io/tuiagger/)

<div align="center">
  <picture>
    <img alt="TUIagger Screenshot" src="./img/demo_ui.png" width="800">
  </picture>
</div>

## Features

- **Two-panel layout** — scrollable tag/endpoint list on the left, details on the right
- **Try it out** — execute requests directly from the terminal with live responses, including a HEADERS table separate from query/path PARAMETERS
- **Manual request builder** — create and save custom requests not in the spec
- **Collections** — store named API specs in `~/.tuiagger/` for quick access
- **Environments** — named variable sets (`dev`, `staging`, `prod`) with `{{variable}}` interpolation
- **Random data** — generate realistic test data with `{{fake.email}}` or `{{fake.number(1,10)}}`
- **Auth support** — configure Bearer token, Basic auth, or API key in the info panel
- **Captures and scripts** — store response values in variables with one key, or run JavaScript (`pm.*`) before and after a request
- **Several APIs in one project** — add further OpenAPI specs, each with its own auth, variables and server
- **Import** — OpenAPI specs from files and URLs, curl commands
- **Headless runs** — `tuiagger run` executes saved requests and their tests, for CI
- **History** — the last 100 requests, reopenable in the builder
- **Connection settings** — timeout, proxy, custom CA, client certificate, redirects
- **Spec problems** — duplicate operation ids, undeclared path parameters and similar mistakes are listed
- **Server switching** — select from servers defined in the spec, or add your own (`,` then `o`)
- **Visual response selection** — enter visual mode to select and yank response body lines
- **Curl generation** — every executed request shows its equivalent curl command in its own colored section, with a dedicated shortcut to yank it to the clipboard

## Installation

### Homebrew (macOS)

```bash
brew tap valVK/tuiagger
brew install tuiagger
```

### Uninstall

```bash
brew uninstall tuiagger
brew untap valVK/tuiagger
```

### From source

Requires Go 1.26+.

```bash
git clone https://github.com/valVK/tuiagger
cd tuiagger
go build -o /usr/local/bin/tuiagger ./cmd/tuiagger
```

Or, with [Task](https://taskfile.dev) installed:

```bash
task build   # builds to ./bin/tuiagger
```

## Usage

```bash
# Load a saved collection
tuiagger PetStore

# Load from a local file
tuiagger ./openapi.json

# Load from a URL
tuiagger https://petstore3.swagger.io/api/v3/openapi.json

# Save a spec as a collection
tuiagger import PetStore https://petstore3.swagger.io/api/v3/openapi.json

# Create an empty collection
tuiagger init MyAPI

# Run saved requests whose name, tag or path contains "login"
tuiagger run MyAPI login --env staging

# List problems in a spec
tuiagger validate ./openapi.json

# List saved collections
tuiagger --list

# Show version
tuiagger --version
```

## Collections

Collections are directories under `~/.tuiagger/<name>/` containing an OpenAPI spec file.

```bash
# Create a collection from a URL or file
tuiagger import MyAPI https://example.com/openapi.json

# Open it
tuiagger MyAPI
```

The spec is kept locally, so the collection opens offline. `Ctrl+R` downloads it again. Importing the same source again does the same. To replace the spec by one from elsewhere, import that with `--force`: saved requests, auth and environments stay, and the old spec is kept as `*.bak`.

Saved manual requests, try-it-out overrides, history, settings, and auth/environment config are stored per-collection as JSON files alongside the spec (writes are atomic — write-to-`.tmp`-then-rename — so a killed process mid-write can't corrupt them).

### Several APIs in one project

```bash
tuiagger import Shop ./shop.yaml ./payments.yaml
tuiagger import Shop https://example.com/mail.json  # add one later
```

Every spec is a collection with its own endpoints, auth, variables, server and saved requests. Inside the app, `I` asks for files or URLs at any time, and `o` creates an empty collection. A project with a single spec lists its tags directly. Keys on a collection:

| Key | Action |
|-----|--------|
| `A` | Edit the collection's auth |
| `V` | Edit its variables in `$EDITOR` |
| `Ctrl+R` | Update its spec from where it was imported |
| `R` / `x` | Rename / delete the collection |
| `m` | New request in it |

A request uses its own auth, else its collection's (`A`), else what its spec asks for. The info panel (`,`) lists the servers and auth schemes of every spec, each with a credential of its own. If a collection has none for a scheme, the first collection's credential for the same scheme is used, but only on that one's server. A collection's variables win over those of the active environment, see [VARIABLES.md](VARIABLES.md).

Importing the same file or URL again updates the spec and keeps everything else.

### Captures

Put the cursor on a value of a JSON response (`J` / `K`), press `=` and name a variable. The value is stored in the active environment now and after every following run of that request, so a login request can feed `{{token}}` to all others. An empty name removes the rule.

### Scripts

`<` edits a request's pre-request script and `>` its post-response script in `$EDITOR`:

```js
// pre-request
pm.request.headers.upsert({ key: 'X-Timestamp', value: Date.now() });

// post-response
pm.test('is created', () => pm.response.to.have.status(201));
pm.environment.set('orderId', pm.response.json().id);
```

Available: `pm.environment`, `pm.variables`, `pm.request`, `pm.response`, `pm.test`, `pm.expect` and `console.log`. Scripts can't access files or the network and are stopped after 2 seconds.

### Headless runs

`tuiagger run <collection> [filter] [--env <name>] [--bail]` runs the saved requests in order, collection by collection; the filter matches collection, tag and request names. Variables set on the way are passed on but not saved. The exit code is 1 if a request fails, a test fails, or a request without tests returns status 400 or higher.

### Relative server URLs

If a spec loaded from disk has a relative server URL (such as `/api/v3`), set a variable named `baseUrl` (e.g. `http://localhost:8080`) in the active environment. Specs loaded from a URL resolve it on their own.

### File uploads

In a `multipart/form-data` body, write `field=@path/to/file`; for binary bodies, just `@path/to/file`. Start a value with `\@` to send a literal `@`.

## Keyboard Shortcuts

As in nvim, letters are commands until you press `i` or `a` to type; `Esc` ends typing and keeps the text. A key acts on the focused panel and means the same everywhere:

| Key | Action |
|-----|--------|
| `j` / `k`, `g` / `G` | Move, first / last |
| `h` / `l` | Focus the left / right panel |
| `i` / `a` | Edit, with the cursor at the start / end |
| `o` | Add a parameter, header, variable, environment or collection |
| `x` | Delete |
| `Space` | Enable / disable |
| `c` | Change the type |
| `/`, `n` / `N` | Find in the focused panel |
| `Tab` | Next section or field |
| `Enter` | Open, select, confirm |
| `t` / `e` | Try out / execute |
| `m` | New manual request |
| `A` | Auth of a collection or request |
| `,` | Info panel (servers, auth, environments, settings) |
| `?` / `q` | Help / quit |

Press `?` inside tuiagger for the cheatsheet. [KEYBINDINGS.md](KEYBINDINGS.md) lists every key.

## Request Body Content Types

When an endpoint (in Try It Out) or a manual request declares more than one request body format, cycle through them with `c` while BODY is focused: `application/json`, `application/x-www-form-urlencoded`, `application/xml`. The body is re-scaffolded for whichever type is selected, and the `Content-Type` header sent on execute always matches it.

### application/x-www-form-urlencoded

The BODY box shows and accepts plain, unescaped `key=value` lines — not the actual percent-encoded wire text. Percent-encoding happens automatically right before the request is sent, so you never have to hand-encode spaces (`%20`/`+`), punctuation, or other special characters yourself.

| Data type | In the BODY box | Sent on the wire |
|---|---|---|
| String | `name=doggie` | `name=doggie` |
| Number | `id=10` | `id=10` |
| Boolean | `available=true` | `available=true` |
| Array of strings/numbers | `tags=a`<br>`tags=b` | `tags=a&tags=b` |
| Nested object | `category={"id":1,"name":"Dogs"}` | `category=%7B%22id%22%3A1%2C%22name%22%3A%22Dogs%22%7D` |
| Array of objects | `photos=[{"url":"a.png"}]` | `photos=%5B%7B%22url%22%3A%22a.png%22%7D%5D` |

Full example — everything above combined into one body:

```
name=doggie
id=10
available=true
weight=12.5
tags=a
tags=b
category={"id":1,"name":"Dogs"}
photos=[{"url":"a.png"}]
```

is sent as:

```
name=doggie&id=10&available=true&weight=12.5&tags=a&tags=b&category=%7B%22id%22%3A1%2C%22name%22%3A%22Dogs%22%7D&photos=%5B%7B%22url%22%3A%22a.png%22%7D%5D
```

A plain array (strings, numbers, booleans) repeats the key once per item — matching how HTML forms encode multi-value fields. A nested object, or an array containing objects, has no natural flat form-field shape, so it's shown and sent as a single compact-JSON value for that key instead.

### application/json

Standard JSON — what's in the BODY box is exactly what's sent, no extra encoding step.

| Data type | Example |
|---|---|
| String | `"name": "doggie"` |
| Number | `"id": 10` |
| Boolean | `"available": true` |
| Null | `"note": null` |
| Array of strings/numbers | `"tags": ["a", "b"]` |
| Nested object | `"category": {"id": 1, "name": "Dogs"}` |
| Array of objects | `"photos": [{"url": "a.png"}]` |

Full example — everything above combined into one body:

```json
{
  "available": true,
  "category": {
    "id": 1,
    "name": "Dogs"
  },
  "id": 10,
  "name": "doggie",
  "note": null,
  "photos": [
    {
      "url": "a.png"
    }
  ],
  "tags": [
    "a",
    "b"
  ],
  "weight": 12.5
}
```

### application/xml

Also sent exactly as shown — no extra encoding step. There's no schema-level element name for a request body, so the root element is always `<root>`; every other tag name comes from its field's key.

| Data type | Example |
|---|---|
| String | `<name>doggie</name>` |
| Number | `<id>10</id>` |
| Boolean | `<available>true</available>` |
| Null | `<note></note>` |
| Array of strings/numbers | `<tags>a</tags>`<br>`<tags>b</tags>` |
| Nested object | `<category><id>1</id><name>Dogs</name></category>` |
| Array of objects | `<photos><url>a.png</url></photos>` |

Full example — everything above combined into one body:

```xml
<?xml version="1.0"?>
<root>
  <available>true</available>
  <category>
    <id>1</id>
    <name>Dogs</name>
  </category>
  <id>10</id>
  <name>doggie</name>
  <note></note>
  <photos>
    <url>a.png</url>
  </photos>
  <tags>a</tags>
  <tags>b</tags>
  <weight>12.5</weight>
</root>
```

A plain array repeats its tag once per item (`<tags>a</tags><tags>b</tags>`), same shape as the form-urlencoded case above. An array of objects repeats the tag with each item's fields nested inside it, rather than a single flat value — XML has no natural "just dump JSON in here" fallback the way a form field does.

## Variables

```
port=8881                     set it: V on a collection, or i > ENVIRONMENTS
{{port}}                      use it in a request
{{fake.email}}                random data, needs no setup
```

[VARIABLES.md](VARIABLES.md) explains the kinds of variables, which one wins, variables in variables and random data.

## Development

```bash
task check    # gofmt-check + go vet + go test — run before committing
task run -- PetStore   # build and run against a collection
task smoke    # copy the bundled Petstore fixture into ~/.tuiagger/PetStore and launch it
```

Test with the Petstore API:
```
https://petstore3.swagger.io/api/v3/openapi.json
```

Tests run on GitHub for every pull request and every push to it. To release, on an up-to-date `master`:

```bash
task bump:patch   # v2.4.1 -> v2.4.2
task bump:minor   # v2.4.1 -> v2.5.0
task bump:major   # v2.4.1 -> v3.0.0
```

Each takes the latest tag, shows what changed since, and asks before it pushes the next one. The pushed tag starts the release: tests, binaries, GitHub release and Homebrew formula.

Run `task` with no arguments to list every available task (build, run, test, vet, fmt, vendor, bump, clean).

## Tech Stack

- [Bubbletea](https://github.com/charmbracelet/bubbletea) — Elm-architecture TUI framework
- [Lipgloss](https://github.com/charmbracelet/lipgloss) — terminal styling
- [Bubbles](https://github.com/charmbracelet/bubbles) — text input / textarea components
- [pb33f/libopenapi](https://github.com/pb33f/libopenapi) — OpenAPI 3.0.x/3.1.x parsing
- [goja](https://github.com/dop251/goja) — JavaScript engine for scripts
- [gofakeit](https://github.com/brianvoe/gofakeit) — test data generation
- Go

## License

MIT
