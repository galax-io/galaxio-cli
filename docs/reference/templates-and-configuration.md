# Templates, Configuration, and Codegen Reference

This reference documents CLI configuration, template source formats, YAML manifests, JSON schema validation, and generated Scala/sbt project layouts.

For step-by-step usage, see [How to scaffold and manage templates](../how-to/scaffold-and-manage-templates.md) and [How to generate Gatling scripts](../how-to/generate-gatling-scripts.md).

## CLI Configuration File

### Location

- **Default path**: `~/.galaxio/config.yaml`
- **Override**: `GALAXIO_CONFIG` environment variable.
- **Behavior**: If the file does not exist, `galaxio` treats the configuration as empty and falls back to defaults.
- **Permissions**: `template configure --registry` leaves the file closed to everyone but its owner (a file open to others becomes `0600`; Linux and macOS), as a registry address may hold a password. It fails on a file open to others that belongs to another user. The address is stored as written. A file saved by an earlier version keeps its permissions until this command is run again, or `chmod 600 ~/.galaxio/config.yaml`.

A user and password written in an `http://` or `https://` address are not printed: results show `***@` in their place, errors and `--verbose` leave them out. They are taken by `--registry`, by `template validate`, in the sources a registry lists and in a `--set Key=Value`.

A secret in the query string of an address is printed as `[FILTERED]`: `https://host/registry.yaml?access_token=[FILTERED]&ref=main`. The request and the saved file keep the real value. A query parameter is taken for a secret when its name ends in `token` or `key`, holds `password`, `secret` or `signature`, is `sig`, `authorization` or `jwt`, or ends in `auth`, `passwd`, `pwd`, `credential` or `credentials`. The masking is done by [GitLab LabKit](https://pkg.go.dev/gitlab.com/gitlab-org/labkit/mask), which also hides some names that are no secret here, such as `title`, `text` or `redirect`. A secret under any other name, under a percent-encoded name, in the path, or after `#` without a `?` of its own is printed as written.

A value with an `@` is repeated and read only if it is one of these, and is shown as `(not shown)` otherwise:

- an `http://` or `https://` address. In a name or password write `@`, `/`, `?` and `#` as `%40`, `%2F`, `%3F` and `%23`, and after the host of an address with them write `@` as `%40`;
- a `github:owner/repo[/path][#ref]` source;
- a path that exists.

A command is refused before it runs, without repeating what was typed (exit code 2), when `--registry` gets a value that is shown as `(not shown)`, when `--repo` or `--version` gets an `@`, when an argument holds a name or password, or when another flag gets such an address written with `://`.

A password written without `http://` or `https://` in front of it, in the value of a flag such as `--dest`, is taken as the path it looks like.

### Schema

```yaml
template:
  registry: github:galax-io/galaxio-template-registry
```

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `template.registry` | `string` | `github:galax-io/galaxio-template-registry` | Default registry source when `--registry` is not passed. |

---

## Template Cache

- **Default directory**: `galaxio/templates` under the OS cache directory (`~/Library/Caches` on macOS, `$XDG_CACHE_HOME` or `~/.cache` on Linux, `%LocalAppData%` on Windows).
- **Override**: `GALAXIO_CACHE_DIR` (templates stored under `<GALAXIO_CACHE_DIR>/templates`).
- **Archive storage**: The archive of a tag `v<packVersion>` is extracted under `<cacheDir>/sources/<sha256(source)>` with a `.ready` marker file and reused by later runs. A source with `#<ref>` is downloaded on every run and not kept.

---

## Network Limits

The limits apply to template commands and to `galaxio update`.

- **Time**: a manifest, the metadata of a release and its checksums are given up after 2 minutes, an archive after 30 minutes.
- **Size**: a response over 256 MiB is an error.

---

## Source Formats

Registry, pack, and validation commands accept the following source schemes:

| Scheme | Syntax | Manifest reading | Materialization (`template init`) |
| --- | --- | --- | --- |
| `github:` | `github:<owner>/<repo>[/<subpath>][#<ref>]` | `raw.githubusercontent.com/<owner>/<repo>/<ref>/<subpath>/<manifest>` (`ref` defaults to `main`). | Downloads `codeload.github.com/<owner>/<repo>/zip/...`. See [GitHub refs](#github-refs). |
| `local:` | `local:<path>` | Reads `<path>/<manifest>` resolved relative to current working directory. | Reads directly from `<path>` without caching. |
| `http://` / `https://` | `https://...` | Fetches exact URL for registry/pack manifests. | Not supported for `template init` rendering (`rendering from URL sources is not supported yet`). |
| Bare path | `<path>` | Treated as a local filesystem path. | Treated as a local filesystem path. |

### GitHub refs

| Source | Registry and pack manifests | Template manifest and files on `template init` |
| --- | --- | --- |
| without `#<ref>` | `main` | tag `v<packVersion>`, cached |
| with `#<ref>` | `<ref>` | `<ref>`, one archive, downloaded on every run |

- `<ref>` is a branch, a tag or a commit and goes to GitHub as written. A source written percent-encoded is decoded once, so a literal `%` before two hex digits is written `%25`.
- `<owner>`, `<repo>`, `<subpath>` and `<ref>` must not contain `.` or `..` segments.
- A `github:` source takes no query string: one with `?name=value` is refused, and nothing is sent.
- `raw.githubusercontent.com` may serve a file up to 5 minutes old, so what `template list`, `template validate` and `doctor` read from a branch can lag behind a push. `template init` and `generate --init` with `#<ref>` read the template manifest from the archive of the files, but still find the template through the pack manifest.

---

## Manifest Formats

### Registry (`galaxio-registry.yaml`)

Schema: [schemas/galaxio-registry.schema.json](../../schemas/galaxio-registry.schema.json) (`$id: https://galaxio.io/schemas/galaxio-registry.schema.json`).

```yaml
apiVersion: galaxio.io/v1
kind: TemplateRegistry
packs:
  - name: examples
    source: local:examples/templates/packs/basic
    description: Local example templates for custom packs
```

**Validation rules** (enforced by CLI validation and JSON schema):

| Field | Required | Type / Constraint |
| --- | --- | --- |
| `apiVersion` | Yes | Must equal `galaxio.io/v1`. |
| `kind` | Yes | Must equal `TemplateRegistry`. |
| `packs` | Yes | Non-empty list (`minItems: 1`). |
| `packs[].name` | Yes | Non-empty string (schema pattern: `^[a-z][a-z0-9-]*$`). |
| `packs[].source` | Yes | Non-empty pack source string. |
| `packs[].description` | No | String description. |

### Template Pack (`galaxio-pack.yaml`)

```yaml
apiVersion: galaxio.io/v1
kind: TemplatePack
name: examples
version: 0.1.0
description: Example local template pack for Galaxio CLI.
templates:
  - name: service
    version: 0.1.0
    path: service
    description: Minimal service skeleton rendered from local files
```

**Validation rules**:

| Field | Required | Type / Constraint |
| --- | --- | --- |
| `apiVersion` | Yes | Must equal `galaxio.io/v1`. |
| `kind` | Yes | Must equal `TemplatePack`. |
| `name` | Yes | Non-empty string. |
| `version` | Yes | Non-empty string. For `github:` packs without `#<ref>`, `template init` resolves git tag `v<version>`. |
| `description` | No | String description. |
| `templates` | No | List of templates in the pack. |
| `templates[].name` | Yes | Non-empty string. Exposed as `<pack.name>/<template.name>`. |
| `templates[].version` | No | String. If empty on a non-placeholder template, `template list` displays `pack.version`. |
| `templates[].path` | No | Relative path to template directory inside the pack. Must not contain `..`. An empty `path` marks a placeholder (`coming soon`) template. |
| `templates[].description` | No | String description. |

### Template (`galaxio-template.yaml`)

```yaml
apiVersion: galaxio.io/v1
kind: Template
name: service
displayName: Example Service
description: Minimal local template example.
engine: go-template
tags:
  - example
  - local
inputs:
  Name:
    type: string
    default: myservice
    description: Project directory and visible service name.
files:
  - from: files
    to: .
  - from: plugins/metrics
    to: .
    if: '{{ .MetricsEnabled }}'
```

**Validation rules**:

| Field | Required | Type / Constraint |
| --- | --- | --- |
| `apiVersion` | Yes | Must equal `galaxio.io/v1`. |
| `kind` | Yes | Must equal `Template`. |
| `name` | Yes | Non-empty string. |
| `displayName` | No | Human-readable name. |
| `description` | No | String description. |
| `engine` | Yes | Must equal `go-template`. |
| `tags` | No | List of string tags. |
| `inputs` | Yes | Non-empty map of input name → `{type, default, description}`. |
| `files` | Yes | Non-empty list of `{from, to, if}` mappings. |

**Template rendering rules**:

- Inputs resolve as: manifest `inputs.<key>.default` → `--values` YAML file (a number or a date keeps the text written in the file, an empty value is an empty string, other non-string values are converted to strings) → `--set Key=Value`.
- All path segments (`files[].to`, relative file paths) and file contents are evaluated with Go `text/template` and fail if a referenced input key is missing.
- `files[].to`, after its values are substituted, must stay inside the destination directory, and `files[].from` inside the template directory, the one that holds `galaxio-template.yaml`. `..` is allowed while the path stays inside, and an absolute path is read as a path inside that directory.
- A symbolic link in a template is followed only while it leads to a place inside the template directory. The rendered file gets the content and the permissions of the file the link leads to.
- A rendered file name must stay inside the directory its `to` names.
- A template that breaks one of these rules is refused with exit code `1`, and nothing is written.
- `files[].if` is optional. When non-empty, it is rendered as a `go-template` expression: `""`, `"0"`, `"false"`, `"no"`, and `"off"` (case-insensitive, trimmed) evaluate to false (skip mapping); any other value evaluates to true.

### Local Example Assets

The repository includes an example registry and pack under [examples/templates/](../../examples/templates/registry/galaxio-registry.yaml):

```text
examples/templates/
  registry/galaxio-registry.yaml
  packs/basic/galaxio-pack.yaml
  packs/basic/service/galaxio-template.yaml
  packs/basic/service/files/...
  packs/basic/service/plugins/metrics/metrics.go
```

---

## Code Generation (`galaxio generate`) Output and Conflicts

### Supported Input Specifications

| Subcommand | Input format | Parsing behavior |
| --- | --- | --- |
| `generate swagger` | Swagger 2.0, OpenAPI 3.0, OpenAPI 3.1 (YAML or JSON) | Parses OpenAPI/Swagger specifications into Gatling actions, scenarios, files of values, and JSON bodies. |
| `generate har` | HAR 1.2 (JSON, requires non-empty `log.entries`) | Parses JSON recordings; skips static assets unless `--include-static` is passed. |
| `generate postman` | Postman Collection v2.1 (JSON, `info.schema` containing `v2.1.0`, non-empty `item`) | Parses JSON collections (`info.schema` must contain `v2.1.0`; `info.name` and `item` must be non-empty). |

### Output Directory Layout

**Without `--init`** (under `--dest`):

| Generated artifact | Path | Condition |
| --- | --- | --- |
| Group actions | `cases/<Group>Actions.scala` | One per request group |
| Authorization | `cases/AuthActions.scala` | With authorization in a HAR or a Postman collection, or security schemes in an OpenAPI description |
| Group scenarios | `scenarios/<Group>Scenario.scala` | One per request group |
| Scenario of all groups | `scenarios/AllScenario.scala` | With two or more groups; one user passes them in the order of the source |
| Files of values | `feeders/<Group>Feeder.scala` | One per request group whose requests have variables |
| Request body templates | `resources/bodies/<request>.json` | Per request with a JSON body |
| Recorded bodies that are not JSON | `resources/bodies/<request>.txt` | `har` and `postman` only |

**With `--init`** (overlaid onto rendered `gatling/scala-sbt` template under `--dest`):

- `cases/`, `feeders/`, and `scenarios/` map to the same directories under `src/test/scala/<PackagePath>/<NameWord>/`.
- `resources/` maps to `src/test/resources/`.
- Derived template inputs injected automatically: `Name` (defaults to the base directory name of `--dest` if unset), `NameWord` (when unset, defaults to the lowercased concatenation of the words of `Name`, with `project` before it when it starts with a digit or is a Scala keyword, or `generated` if empty), `Package` (`--package`), and `PackagePath` (`--package` with `.` replaced by `/`).
- When the source has requests, three more inputs make the simulations run them: `ScenarioObject` (`<Group>Scenario`, or `AllScenario` with several groups), `DebugRequests` (the number of generated requests), and `HttpExampleEnabled` (`false`, so that the project has no example `GET /`). A value from `--values` or `--set` takes precedence, and with a `ScenarioObject` of your own `HttpExampleEnabled` is not passed. A template that does not declare all three is rendered with a warning, and its simulations do not run the generated scenario.
- `Debug` passes when no request failed and at least `DebugRequests` succeeded. It stops after `testDuration` (input `TestDuration`, 5 seconds by default). Successful requests of enabled plugins and followed redirects count too.
- Rendered Scala package when `--init` is active: `<--package>.<NameWord>`.
- If `--dest` is non-empty when `--init` is passed, `--if-exists` must be explicitly specified on the command line; otherwise the command fails with exit `1`.
- An executable file of the template stays executable, and every other file gets the usual permissions; a file that already exists keeps its own.

### Names

- A request is named after its `operationId`, its name in the collection, or its method and path; a group after its tag or the first segment of its path, its folder, or its host. Every character but letters and digits separates words, and letters of any alphabet are kept.
- A name that Scala or the generated code does not allow gets `Request`: `type` → `typeRequest`, `2fa` → `request2fa`.
- A repeated name, compared without case, gets a number in the order of the source: `postPets`, `postPets2`. So does a group that would take a file of the project: `Auth` next to `AuthActions.scala`, `All` with several groups, and `Http`, `Kafka`, `Jdbc`, `Amqp` with `--init`.
- Names with letters outside ASCII need a UTF-8 locale when `sbt` runs, for example `LC_ALL=C.UTF-8`.

### Authorization of HAR and Postman

`AuthActions` reads the settings with `getStringParam` of gatling-picatinny when the simulation starts, and `authorize` puts them into the session. Every group scenario and `AllScenario` run it once per virtual user before their requests. A request gets the authorization of the collection as Postman applies it, with inheritance from folders, over a block without a type, and with `noauth`. As Postman does, it takes the place of the header or the query parameter it is sent in, and OAuth 2.0 takes both the `Authorization` header and `access_token`. A `bearer` or OAuth 2.0 block without a token and a `jwt` block without a key do not replace the `Authorization` header of a request that has one: that header is its authorization.

| Source | Request | Settings without a variable |
| --- | --- | --- |
| Postman `bearer` | `Authorization: Bearer …` | `token` |
| Postman `basic` | `.basicAuth` | `basicUsername`, `basicPassword` |
| Postman `apikey` | A header or a query parameter with the name of the key | The name of the key, such as `xApiKey` |
| Postman `oauth2` | `Authorization` with `headerPrefix` (no field: `Bearer`; empty: the token alone), or the query parameter `access_token` | `token` |
| Postman `jwt` with `HS256`–`HS512` | A token signed by picatinny, as a header or a query parameter | `jwtSecret` |
| Postman `jwt` with `RS…` or `ES…` | The same | `jwtPrivateKeyFile`: the path of the key |
| A header `Authorization: Bearer x`, `Token x`, `JWT x` or `ApiKey x` | The same word before the value | `token` |
| A header `Authorization: Basic x` | `.basicAuth` | `basicUsername`, `basicPassword` |
| Any other header `Authorization` | The whole header | `authorization` |

- A field that is one variable, such as `{{service_token}}`, names its setting: `serviceToken`, read from `SERVICE_TOKEN`. A name that the system, the JVM or the template already uses gets `auth` before it: `{{user}}` → `authUser`.
- With `--init`, each setting is added to `src/test/resources/simulation.conf` as `<setting> = ${?<VARIABLE>}`, without a default, with one line that adds the settings to `picatinny.redaction.additionalSensitiveKeys`, so that a run logs none of their values. Without `--init`, or when the template has no such file, a warning lists these lines.
- The credentials of the source are never copied: tokens, passwords, keys and secrets of every `auth` block and `Authorization` header, sent or not. A variable that holds one is not written to a file of values.
- An authorization with a variable in its name or prefix, such as `{{headerName}}`, is not generated, and a warning names the request.
- When another credential than before takes a setting, a warning names the request: all requests send the same value.
- A JWT is written with only some values of the collection: the registered claims `iss`, `sub`, `aud`, `exp`, `nbf`, `iat` and `jti` when they are a text, a number or a list of them, and the header parameters `typ`, `cty` and `kid`; `alg` is the algorithm of the block. A `{{variable}}` in the header or the claims becomes a setting.
- Any other claim or header parameter with a value of its own becomes a setting named after it: `department` → `jwtClaimDepartment`, read from `JWT_CLAIM_DEPARTMENT`. Its value goes into the token as the setting holds it: inside quotes for a text, as JSON for a number, a boolean, an object or a list. A member with no value of its own, such as `{"id": "{{userId}}"}`, is kept as it is. Names of claims are written as they are.
- A JWT is not signed, and the request sends `Bearer #{token}` with a warning, when the header or the claims are no JSON object or hold `#{`, a backslash before a variable, a `{{$dynamic}}` variable or `{{` that names no variable, and with a base64 secret or another algorithm than those above.
- With `--if-exists suffix` or `skip`, a warning says when the `AuthActions.scala` that stays declares no `authorize`, or the `simulation.conf` that stays lacks a line of the settings.

### Files of values

A variable is written `#{name}` and takes its value from `feeders/<Group>Feeder.scala`. The comment above the value names each request and place that uses it, and its source:

```scala
// GET /orders, query "status": example from the specification
"status" -> "new",

// TODO GET /orders/{orderId}, path "orderId": the specification has no value
// DELETE /orders/{orderId}, path "orderId"
// "orderId" -> "",
```

**Sources**, the first that has a value:

| Source | Comment |
| --- | --- |
| `example`, then `examples` of the parameter or the body, then of its schema | `example from the specification` |
| `default` | `default from the specification` |
| The first value of `enum` | `first value of the enum` |
| The type and the format, within `minimum` and `maximum` | `made up from the type <type> (<format>)` |
| HAR | `recorded in the HAR` |
| Postman request or collection variable | `value from the collection` |

`pattern` and `minLength` are not considered. An array has one element.

**`TODO`**: a commented-out line for a value only you know. Until you fill it in, Gatling does not send the request and logs `No attribute named '<name>' is defined`. It stands for:

- a path parameter, a secret, or a Postman variable without a value in the source;
- a file of a form, an object in a parameter, and a field without a type, such as `allOf` or `oneOf`;
- a value longer than 65,535 bytes, which Scala does not compile;
- a secret recorded in a HAR or written in a Postman collection, whose value is never copied.

**Secrets**: `format: password` and names with the words `authorization`, `auth`, `token`, `jwt`, `secret`, `password`, `passwd`, `pwd`, `session`, `sid`, `credential`, `credentials`, `apikey`, `csrf`, `xsrf`, `api key`, `subscription key`, `private key`, or `access key`, or a word that ends in `token`, `password`, `secret`, `sessionid`, `sessid`, or `apikey`. In a HAR and a Postman collection also every cookie, everything in the authorization settings, and every collection variable used in one of these places. An example of a secret in an OpenAPI description is used: it is published with the description.

Not recognised, and copied as they are: a secret in a path, in a recorded body that is not JSON, in a Postman pre-request script, which becomes a comment, and under any other name.

**Sharing**: places of one group with the same name, type, and format share a variable unless their values differ; the second variable is then called `<request><Name>`. Groups share a name only for the same value; otherwise the later group calls it `<group><Name>`.

### Content of a request

| Source | Generated code |
| --- | --- |
| JSON body | `ElFileBody` and `.asJson`; a type such as `application/merge-patch+json` is kept in `Content-Type` |
| `application/x-www-form-urlencoded` | `.formParam` per field and `.asFormUrlEncoded` |
| `multipart/form-data` | `.formParam`, `.formUpload` for a file, and `.asMultipartForm` |
| Any other body | Its own `Content-Type`, and one variable for the whole text; a recorded text stays in a file |
| Cookies | One `Cookie` header |
| Header parameters `Accept` and `Content-Type` | Only with a value in the source |
| Responses | A check of the first `2xx` status, or else of the first `3xx`; for a HAR, of the recorded one. With `3xx`, redirects are not followed. Without such a status, Gatling's own check applies: `200`–`209` or `304`. |

A schema that refers to itself is cut at its first repetition.

### What is not generated

Each of these is named in a warning with its request:

- OpenAPI: an object in a form field; an object in a parameter, which gets a `TODO`; a form without fields; a body that has neither a schema nor an example; a value longer than 65,535 bytes.
- OpenAPI and Swagger: a body with more than 50,000 fields, elements and values once its references are followed, and the value of a parameter with as many. A document may have 2,000,000 of them in all; past that, no later body or parameter value is generated.
- HAR: a form without fields. A request to another host than the first is generated and goes to `baseUrl`; the warning names the host.
- Postman: `graphql` and `file` bodies and a `raw` form body whose fields cannot be read.
- HAR and Postman authorization: Digest, Hawk, AWS, NTLM, Negotiate, OAuth 1.0 and other schemes; an OAuth 2.0 token of type `mac`. A JWT that cannot be signed, with `PS…`, a base64 secret, a dynamic variable, a header or claims that are no JSON, or `#{`, sends `Bearer #{token}` instead.

These get no warning: the security schemes of an OpenAPI description, for which `AuthActions.scala` has a placeholder; the parts of `allOf` and `oneOf`, which are one `TODO`; and values that pass from the response of one request to the next.

### Conflict Resolution Strategies (`--if-exists`)

| Strategy | Behavior when target file exists | Reported status counter |
| --- | --- | --- |
| `suffix` (default) | Writes a copy alongside the existing file: `<name>.scala.generated` for a Scala file, which `sbt` does not compile, `<name>.generated.<ext>` for any other, and `<name>.generated` without an extension. | `filesWritten` |
| `merge` | Overwrites target file with `<<<< generated` / `====` / `>>>> existing` conflict markers. | `filesConflicted` |
| `skip` | Leaves existing file untouched and writes `warning: skipped existing file <path>` to `stderr`. | `filesSkipped` |
| `overwrite` | Replaces existing file; skips write (no warning, increments `filesSkipped`) if byte content is identical. | `filesOverwritten` (or `filesSkipped` if identical) |

A scenario of a group that stays on disk and has no `chain`, as one an earlier `galaxio` generated, cannot be run by `AllScenario`. When `AllScenario.scala` does not exist yet, `suffix` then writes it as `AllScenario.scala.generated` and `skip` does not write it, both with a warning: take over the new scenarios first.

A file whose content already equals the generated one is left untouched and counted in `filesSkipped`, whatever the strategy; only `skip` warns about it. `suffix` also leaves an identical copy untouched.
