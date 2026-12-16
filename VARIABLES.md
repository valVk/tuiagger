# Variables

A variable is a name with a text value. Write `{{name}}` in a request, and the value is filled in when the request is sent.

## Kinds of variables

| Kind | Set with | Applies to | Stored |
|------|----------|------------|--------|
| Collection | Select the collection, press `V`, write one `name=value` per line | That collection | Yes |
| Environment | `,`, `j` down to ENVIRONMENTS: `o` creates one, `i` opens it, `o` there adds a variable, `Enter` in the list activates it | All collections, while it is active | Yes |
| Captured | `=` on a value in a JSON response | Set again after every run of that request | Yes, see below |
| Script | `pm.variables.set('name', 'value')` | That one run of the request | No |
| Script, kept | `pm.environment.set('name', 'value')` | Following requests too | Yes, see below |

**Which one wins**, if several have the same name: script (`pm.variables`), then collection, then environment.

**Where captured and kept values go**: to the collection if it has that variable already, else to the active environment, else to the collection.

A project with a single spec has no collection row, so use an environment there.

Values are always text; there are no numbers or lists. What they become depends on where you put them, see [JSON bodies](#json-bodies).

## Names and values

- Enter the name alone: `port=8881`, not `{{port}}=8881`.
- Names consist of letters, digits, `_` and `-`, and don't start with a digit.
- Values need no quotes.

## Which braces where

| Written as | Where | Filled in with |
|------------|-------|----------------|
| `{{port}}` | Parameter values, headers, paths, bodies, credentials, values of other variables | The variable |
| `{port}` | The server URL in the spec, such as `http://localhost:{port}` | The variable with that name, else the spec's default |
| `{petId}` | The path of an endpoint | The path parameter in PARAMETERS, not a variable. Its value may be `{{petId}}` |
| `{{fake.uuid}}` | The same places as `{{port}}` | [Random data](#random-data) |

To change the port of a spec whose server is `http://localhost:{port}`, set `port=8881`. Nothing else is needed. If the spec lists values for a server variable, yours is used even if it is not among them; the info panel (`,`) shows the value in use and points that out.

The variable `baseUrl` is special: it supplies the host if the spec has none, such as a file whose server is `/api/v3`.

### JSON bodies

Put quotes around strings yourself:

```json
{"name": "{{name}}", "age": {{age}}}
```

## Variables in variables

A value can refer to other variables, but only with braces:

```
anotherPort=34
port={{anotherPort}}
url=http://localhost:{{port}}
```

| Request has | `port` is | Sent |
|-------------|-----------|------|
| `{{port}}` | `{{anotherPort}}` | `34` |
| `{{port}}` | `anotherPort` | `anotherPort`, as text |
| `{{url}}` | `{{anotherPort}}` | `http://localhost:34` |

References are followed up to 10 levels deep. They may cross over: a collection's `url` uses the active environment's `port` if the collection has none.

## Random data

`{{fake.function}}` is replaced with generated data, and `{{fake.function(1,10)}}` passes arguments. It needs no setup and works wherever a variable does.

| Write | For example |
|-------|-------------|
| `{{fake.name}}`, `{{fake.firstname}}`, `{{fake.lastname}}`, `{{fake.jobtitle}}` | Ada Moore |
| `{{fake.email}}`, `{{fake.username}}`, `{{fake.phone}}` | ada@example.com |
| `{{fake.password}}`, `{{fake.password(true,true,true,false,false,20)}}` | lower, upper, digits, special, space, length |
| `{{fake.uuid}}` | 02e51106-6c1c-45eb-abcc-5420bcad7062 |
| `{{fake.number(1,10)}}`, `{{fake.price(1,100)}}`, `{{fake.digitn(6)}}` | 7 |
| `{{fake.bool}}` | true |
| `{{fake.date}}`, `{{fake.date(yyyy-MM-dd)}}` | Any date |
| `{{fake.pasttime}}`, `{{fake.futuretime}}` | A time in the last or next hours |
| `{{fake.daterange(2024-01-01,2024-12-31,yyyy-MM-dd)}}` | 2024-04-30 |
| `{{fake.word}}`, `{{fake.sentence(5)}}`, `{{fake.paragraph(1,3,8," ")}}` | paragraphs, sentences, words, separator |
| `{{fake.street}}`, `{{fake.city}}`, `{{fake.state}}`, `{{fake.zip}}`, `{{fake.country}}` | Dallas |
| `{{fake.company}}`, `{{fake.productname}}`, `{{fake.creditcardnumber}}` | |
| `{{fake.url}}`, `{{fake.domainname}}`, `{{fake.ipv4address}}`, `{{fake.useragent}}` | 10.125.138.125 |
| `{{fake.hexcolor}}`, `{{fake.color}}` | #a1b2c3 |
| `{{fake.randomstring(new,paid,sent)}}` | One of the arguments |
| `{{fake.numerify("+1 ### ###")}}`, `{{fake.regex("[A-Z]{3}-[0-9]{4}")}}` | KWD-4821 |
| `{{fake.person}}`, `{{fake.address}}` | A JSON object |

The data comes from gofakeit, and about 300 of its functions work: see [all functions](https://github.com/brianvoe/gofakeit/tree/v6.28.0#functions). Take the name from there, in any case: `Number(min, max int)` is `{{fake.number(1,10)}}`. Not available are those that make files, or take templates or other functions: `csv`, `json`, `xml`, `sql`, `fixed_width`, `svg`, `imagejpeg`, `imagepng`, `template`, `generate`, `map`, `weighted` and `teams`.

- Put quotes around text arguments with a comma in them: `{{fake.randomstring("a, b", c)}}`.
- A wrong name or argument is an error, and the request isn't sent.
- Every occurrence gets a new value, and so does every run. That is also true for a variable like `id={{fake.uuid}}`: each `{{id}}` is another one.
- To use one random value in several places, set it in a pre-request script (`<`) and write `{{id}}` in the request:

```js
pm.variables.set('id', pm.variables.replaceIn('{{fake.uuid}}'));
```

## If a value doesn't arrive

- Something like `{{port}}` shows up in the request: no variable has that name. Check the spelling, that there are no spaces inside the braces, and that the right environment is active (see the header bar). In a URL this is an error, and the request isn't sent.
- The value is a different one: the collection may have the same variable. Its page in the right panel lists its variables and marks those used instead of the environment's.
