# Templates, Configuration, and Codegen Reference

This reference documents CLI configuration, template source formats, YAML manifests, JSON schema validation, and generated Scala/sbt project layouts.

For step-by-step usage, see [How to scaffold and manage templates](../how-to/scaffold-and-manage-templates.md) and [How to generate Gatling scripts](../how-to/generate-gatling-scripts.md).

## CLI Configuration File

### Location

- **Default path**: `~/.galaxio/config.yaml`
- **Override**: `GALAXIO_CONFIG` environment variable.
- **Behavior**: If the file does not exist, `galaxio` treats the configuration as empty and falls back to defaults.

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
- **Archive storage**: Remote GitHub sources are extracted under `<cacheDir>/sources/<sha256(source)>` with a `.ready` marker file.
- **Download limit**: 256 MiB per HTTP response.

---

## Source Formats

Registry, pack, and validation commands accept the following source schemes:

| Scheme | Syntax | Manifest reading | Materialization (`template init`) |
| --- | --- | --- | --- |
| `github:` | `github:<owner>/<repo>[/<subpath>][#<ref>]` | `raw.githubusercontent.com/<owner>/<repo>/<ref>/<subpath>/<manifest>` (`ref` defaults to `main`). | Downloads `codeload.github.com/<owner>/<repo>/zip/...` into cache. Pack templates resolve to tag `v<packVersion>` unless `packVersion` is empty. |
| `local:` | `local:<path>` | Reads `<path>/<manifest>` resolved relative to current working directory. | Reads directly from `<path>` without caching. |
| `http://` / `https://` | `https://...` | Fetches exact URL for registry/pack manifests. | Not supported for `template init` rendering (`rendering from URL sources is not supported yet`). |
| Bare path | `<path>` | Treated as a local filesystem path. | Treated as a local filesystem path. |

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
| `version` | Yes | Non-empty string. For `github:` packs, `template init` resolves git tag `v<version>`. |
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

- Inputs resolve as: manifest `inputs.<key>.default` → `--values` YAML file (non-string values converted to strings) → `--set Key=Value`.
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
| `generate swagger` | Swagger 2.0, OpenAPI 3.0, OpenAPI 3.1 (YAML or JSON) | Parses OpenAPI/Swagger specifications into Gatling actions, scenarios, and JSON bodies. |
| `generate har` | HAR 1.2 (JSON, requires non-empty `log.entries`) | Parses JSON recordings; skips static assets unless `--include-static` is passed. |
| `generate postman` | Postman Collection v2.1 (JSON, `info.schema` containing `v2.1.0`, non-empty `item`) | Parses JSON collections (`info.schema` must contain `v2.1.0`; `info.name` and `item` must be non-empty). |

### Output Directory Layout

**Without `--init`** (under `--dest`):

| Generated artifact | Path | Condition |
| --- | --- | --- |
| Group actions | `cases/<Group>Actions.scala` | One per request group |
| Auth placeholder | `cases/AuthActions.scala` | When spec defines security/auth schemes |
| Group scenarios | `scenarios/<Group>Scenario.scala` | One per request group |
| Request body templates | `resources/bodies/<request>.json` | Per request with a body schema/payload |

**With `--init`** (overlaid onto rendered `gatling/scala-sbt` template under `--dest`):

- `cases/` and `scenarios/` map to `src/test/scala/<PackagePath>/<NameWord>/cases/` and `.../scenarios/`.
- `resources/` maps to `src/test/resources/`.
- Derived template inputs injected automatically: `Name` (defaults to the base directory name of `--dest` if unset), `NameWord` (when unset, defaults to the lowercased concatenation of the words of `Name`, or `generated` if empty), `Package` (`--package`), and `PackagePath` (`--package` with `.` replaced by `/`).
- Rendered Scala package when `--init` is active: `<--package>.<NameWord>`.
- If `--dest` is non-empty when `--init` is passed, `--if-exists` must be explicitly specified on the command line; otherwise the command fails with exit `1`.
- An executable file of the template stays executable, and every other file gets the usual permissions; a file that already exists keeps its own.

### Conflict Resolution Strategies (`--if-exists`)

| Strategy | Behavior when target file exists | Reported status counter |
| --- | --- | --- |
| `suffix` (default) | Writes `<name>.generated.<ext>` (or `<name>.generated` if no extension) alongside the existing file. | `filesWritten` |
| `merge` | Overwrites target file with `<<<< generated` / `====` / `>>>> existing` conflict markers. | `filesConflicted` |
| `skip` | Leaves existing file untouched and writes `warning: skipped existing file <path>` to `stderr`. | `filesSkipped` |
| `overwrite` | Replaces existing file; skips write (no warning, increments `filesSkipped`) if byte content is identical. | `filesOverwritten` (or `filesSkipped` if identical) |

A file whose content already equals the generated one is left untouched and counted in `filesSkipped`, whatever the strategy; only `skip` warns about it. `suffix` also leaves an identical `<name>.generated.<ext>` untouched.
