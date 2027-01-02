# CLI Reference

This reference describes the `galaxio` command tree, flags, output encodings, environment variables, and exit codes.

For task-oriented workflows, see the [how-to guides](../how-to/README.md). For design rationale, see the [explanation guides](../explanation/README.md).

## Global Contract

### Invocation and Streams

**Signature**

```text
galaxio [flags] [command]
```

**Output streams**

- Human-readable output and `-o json` payloads are written to `stdout`.
- Errors, warnings, `[verbose]` diagnostic lines, and the `report` progress block are written to `stderr`.
- Machine-readable `-o json` output is a single JSON document terminated by a single newline (`\n`).

### Exit Codes

| Exit code | Meaning |
| --- | --- |
| `0` | Command completed successfully. |
| `1` | Runtime failure while executing a valid command. |
| `2` | Usage error: invalid flag, invalid argument, unknown command, or invalid option combination. |

### Global Flags

Every command inherits these flags:

| Flag | Short | Type | Default | Behavior |
| --- | --- | --- | --- | --- |
| `--help` | `-h` | `bool` | `false` | Print command help to `stdout` and exit `0`. An invalid flag value, such as an unsupported `-o`, is still rejected with exit `2`. |
| `--no-color` | — | `bool` | `false` | Disable ANSI colour sequences in output. Also enabled when `NO_COLOR` is non-empty. |
| `--quiet` | `-q` | `bool` | `false` | Suppress non-essential `stdout` output (and the `report` progress block). Cannot be combined with `--verbose`. |
| `--verbose` | `-v` | `bool` | `false` | Write `[verbose] ...` diagnostics to `stderr`. Cannot be combined with `--quiet`. |

**Root-only flag**

| Flag | Type | Default | Behavior |
| --- | --- | --- | --- |
| `--version` | `bool` | `false` | Print the clean version string and exit `0`. |

**Validation**

- Passing `--verbose` and `--quiet` together exits `2` (`--verbose and --quiet cannot be used together`).
- Passing positional arguments to `galaxio` alone exits `2`.
- A name or password of an address, typed where no address is taken, exits `2` and is not repeated. Which values with an `@` are taken and printed: [the configuration file](templates-and-configuration.md#cli-configuration-file).

### Environment Variables

#### `GALAXIO_CONFIG`

- **Parameters / Values**: File path to the CLI YAML configuration file.
- **Default**: `~/.galaxio/config.yaml` (under the current user's home directory).
- **Behavior**: Overrides the path read and written by `galaxio template configure`, `galaxio template list`, `galaxio template init`, `galaxio generate --init`, and `galaxio doctor`.

#### `GALAXIO_CACHE_DIR`

- **Parameters / Values**: Directory path for cached remote template sources.
- **Default**: `galaxio/templates` under the OS cache directory (`~/Library/Caches` on macOS, `$XDG_CACHE_HOME` or `~/.cache` on Linux, `%LocalAppData%` on Windows); templates are stored under `<GALAXIO_CACHE_DIR>/templates` when the variable is set.
- **Behavior**: Overrides the template archive cache root used by `galaxio template init`, `galaxio generate --init`, and `galaxio template clear-cache`.

#### `NO_COLOR`

- **Parameters / Values**: Any non-empty string.
- **Default**: Unset (`""`).
- **Behavior**: Equivalent to passing `--no-color`.

---

## Commands

### `galaxio version`

Print version, commit, and build date metadata embedded in the binary.

**Signature**

```text
galaxio version [flags]
```

**Parameters**

| Flag | Short | Type | Default | Accepted values |
| --- | --- | --- | --- | --- |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

Positional arguments are not accepted.

**Output**

- `-o text`: `galaxio <version> (commit <commit>, built <date>)`
- `-o json`:

```json
{
  "version": "dev",
  "commit": "none",
  "date": "unknown"
}
```

**Errors / Exit codes**

- `0` on success.
- `2` on unexpected positional arguments or unsupported `-o` value.
- `1` on output write failure.

**Defaults / Limits**

- Release builds embed version, commit, and build date metadata at compile time; local builds fall back to Go build metadata (module version, VCS revision/time) when present, or `dev` / `none` / `unknown`. Leading `v` is stripped from `version`.

**Example**

```sh
galaxio version -o json
```

---

### `galaxio doctor`

Check CLI configuration, template registry reachability, and pack manifests.

**Signature**

```text
galaxio doctor [flags]
```

**Parameters**

| Flag | Short | Type | Default | Accepted values |
| --- | --- | --- | --- | --- |
| `--registry` | — | `string` | `""` | Registry source (`github:owner/repo[/subpath][#ref]`, `local:path`, `http(s)://...`, or filesystem path). |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

Positional arguments are not accepted.

**Output**

- `-o text` (suppressed by `--quiet`):
  ```text
  OK template registry: <registry>
  OK template entries: <count>
  ```
- `-o json`:
  ```json
  {
    "registry": "github:galax-io/galaxio-template-registry",
    "status": "ok",
    "templateEntries": 1
  }
  ```

**Errors / Exit codes**

- `0` when the registry and all declared pack manifests load and validate.
- `2` on positional arguments or invalid `-o` value.
- `1` when configuration loading, registry fetching, or pack validation fails.

**Defaults / Limits**

- Registry resolution order: `--registry` flag → `template.registry` in configuration file → `github:galax-io/galaxio-template-registry`.

**Example**

```sh
galaxio doctor --registry local:examples/templates/registry -o json
```

---

### `galaxio update`

Update the running `galaxio` binary from GitHub Releases after SHA-256 checksum verification.

**Signature**

```text
galaxio update [flags]
```

**Parameters**

| Flag | Short | Type | Default | Accepted values |
| --- | --- | --- | --- | --- |
| `--repo` | — | `string` | `galax-io/galaxio-cli` | GitHub `owner/repo`. |
| `--version` | — | `string` | `""` | Target release version (with or without leading `v`); empty selects `/releases/latest`. |
| `--dry-run` | — | `bool` | `false` | Check for an update and resolve asset metadata without installing. |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

Positional arguments are not accepted.

**Output**

- `-o text` (suppressed by `--quiet`):
  - Updated: `Updated galaxio from <current> to <target>`
  - Dry-run with available update: `Update available: <current> -> <target> (<asset>)`
  - Up to date: `galaxio is already up to date (<current>)`
- `-o json`:
  ```json
  {
    "currentVersion": "0.15.0",
    "targetVersion": "0.16.0",
    "updated": true,
    "dryRun": false,
    "assetName": "galaxio_0.16.0_linux_amd64.tar.gz"
  }
  ```
  (`assetName` is omitted when no newer version is found.)

**Errors / Exit codes**

- `0` on success (including when already up to date or `--dry-run`).
- `2` on positional arguments or invalid `-o` value.
- `1` on GitHub API errors, missing release asset or `checksums.txt`, SHA-256 mismatch, archive extraction failure, or executable replacement failure.

**Defaults / Limits**

- Expects release archive `galaxio_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) and `checksums.txt` in the release assets.
- The release metadata and `checksums.txt` are given up after 2 minutes, the archive after 30 minutes.
- A response over 256 MiB is an error.

**Example**

```sh
galaxio update --dry-run
```

---

### `galaxio template`

Namespace parent for template discovery, configuration, rendering, pack validation, and cache management. Invoking `galaxio template` with no subcommand prints help and exits `0`. Positional arguments to the parent exit `2`.

#### `galaxio template list`

List templates from a Galaxio template registry.

**Signature**

```text
galaxio template list [flags]
```

**Parameters**

| Flag | Short | Type | Default | Accepted values |
| --- | --- | --- | --- | --- |
| `--registry` | — | `string` | `""` | Registry source override. |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

Positional arguments are not accepted.

**Output**

- `-o text`: Grouped by pack with `Pack`, `Pack version`, `Source`, and a tab-aligned table (`Template`, `Version`, `Description`). Placeholder templates display `coming soon` under `Version`.
- `-o json`: JSON array of template objects:
  ```json
  [
    {
      "name": "examples/service",
      "pack": "examples",
      "packVersion": "0.1.0",
      "version": "0.1.0",
      "source": "local:examples/templates/packs/basic",
      "description": "Minimal service skeleton rendered from local files",
      "templates": 1,
      "placeholder": false
    }
  ]
  ```
  (`version` and `description` are omitted when empty.)

**Errors / Exit codes**

- `0` on success.
- `2` on positional arguments or invalid `-o` value.
- `1` when config, registry, or pack manifest reading or validation fails.

**Example**

```sh
galaxio template list --registry local:examples/templates/registry -o json
```

#### `galaxio template init`

Initialize a project from a template in a registry.

**Signature**

```text
galaxio template init <template> [flags]
```

**Parameters**

| Argument / Flag | Short | Type | Default | Accepted values / Behavior |
| --- | --- | --- | --- | --- |
| `<template>` | — | positional | required (1 arg) | Template identifier `<pack>/<template>`. |
| `--destination` | `-d` | `string` | `.` | Target directory to render files into. |
| `--registry` | — | `string` | `""` | Registry source override. |
| `--values` | — | `string` | `""` | Path to a YAML file mapping input keys to values. |
| `--set` | — | `[]string` | `nil` | Inline `Key=Value` override (repeatable; overrides `--values`). |
| `--overwrite` | — | `bool` | `false` | Replace existing files that differ from the template, without a question. |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

**Existing files**

A file is in the way when the template renders it and the destination has it with other content. Files the template does not render, and files with the same content, are never in the way.

| Files in the way | Behavior |
| --- | --- |
| None | Renders the template. |
| Some, with `--overwrite` | Renders the template and replaces them. |
| Some, on a terminal | Lists them on stderr and asks `Overwrite them? [y/N]`. `y` or `yes` replaces them; any other answer writes nothing and exits `1`. |
| Some, without a terminal on stdin and stderr | Writes nothing, names them on stderr and exits `1`. |

**Output**

- Rendered template:
  - `-o text` (suppressed by `--quiet`): `Rendered <template> to <destination> (<files> files)`
  - `-o json`:
    ```json
    {
      "template": "examples/service",
      "version": "0.1.0",
      "packVersion": "0.1.0",
      "source": "local:examples/templates/packs/basic",
      "destination": "/abs/path/to/dest",
      "files": 4,
      "status": "rendered"
    }
    ```
- Placeholder template (pack entry with empty `path`):
  - `-o text` (suppressed by `--quiet`): `Template <template> is coming soon`
  - `-o json`: JSON object with `"status": "coming_soon"`, `"destination": ""`, and `"files": 0`.

**Errors / Exit codes**

- `0` on success (including placeholder templates).
- `2` when `<template>` is missing or extra positional args are passed, `--values` file cannot be read or decoded, a `--set` entry lacks `Key=Value` or has an empty key, `-o` is invalid, or the template is not found.
- `1` on registry/pack/template fetch, validation, or rendering errors, and when existing files differ from the template and were not to be replaced.

**Defaults / Limits**

- A `github:` pack without `#<ref>` is rendered from tag `v<packVersion>`, which is cached; with `#<ref>` the template manifest and the files come from that ref on every run. See [GitHub refs](templates-and-configuration.md#github-refs).
- Manifests are given up after 2 minutes and the archive after 30 minutes; a response over 256 MiB is an error.
- Templates use Go's `text/template` syntax and fail on missing input keys.

**Example**

```sh
galaxio template init examples/service \
  --registry local:examples/templates/registry \
  --set Name=orders-api \
  -d ./tmp/orders-api
```

#### `galaxio template configure`

Read or update persistent template registry configuration.

**Signature**

```text
galaxio template configure [flags]
```

**Parameters**

| Flag | Type | Default | Behavior |
| --- | --- | --- | --- |
| `--registry` | `string` | `""` | Persist `template.registry` to the config file and print effective config. |
| `--show` | `bool` | `false` | Print config file path and resolved registry. |

Positional arguments are not accepted. There is no `-o` flag on this command.

The saved file is readable by its owner only, and a user and password in the address are printed as `***@`, a secret in its query string as `[FILTERED]`: see [the configuration file](templates-and-configuration.md#cli-configuration-file).

**Output**

```text
config: /path/to/config.yaml
registry: github:galax-io/galaxio-template-registry
```

**Errors / Exit codes**

- `0` on success.
- `2` on unexpected positional arguments or unknown flags.
- `1` on config path resolution, read, or write failure.

**Example**

```sh
galaxio template configure --registry local:examples/templates/registry
```

#### `galaxio template validate`

Validate a template pack and all non-placeholder template manifests it declares.

**Signature**

```text
galaxio template validate <source> [flags]
```

**Parameters**

| Argument / Flag | Short | Type | Default | Accepted values |
| --- | --- | --- | --- | --- |
| `<source>` | — | positional | required (1 arg) | Pack source (`local:path`, `github:owner/repo[/subpath][#ref]`, `http(s)://...`, or directory path). |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

**Output**

- `-o text` (suppressed by `--quiet`): `Template pack <source> is valid`
- `-o json`:
  ```json
  {
    "source": "local:examples/templates/packs/basic",
    "status": "valid"
  }
  ```

**Errors / Exit codes**

- `0` when the pack and its templates pass validation.
- `2` when `<source>` is missing, extra arguments are given, or `-o` is invalid.
- `1` when pack or template manifest reading, decoding, or validation fails.

**Example**

```sh
galaxio template validate local:examples/templates/packs/basic
```

#### `galaxio template clear-cache`

Remove the cached remote template sources directory.

**Signature**

```text
galaxio template clear-cache [flags]
```

**Parameters**

Accepts only global flags; no positional arguments and no `-o` flag.

**Output**

- `stdout` (suppressed by `--quiet`): `Cleared template cache: <path>`

**Errors / Exit codes**

- `0` on success.
- `2` on unexpected positional arguments.
- `1` if resolving or removing the cache directory fails.

**Example**

```sh
galaxio template clear-cache
```

---

### `galaxio generate`

Namespace parent for generating Gatling Scala/sbt source files from API specifications. Invoking `galaxio generate` with no subcommand prints help and exits `0`. Positional arguments to the parent exit `2`.

#### Shared `generate` Persistent Flags

All `generate` subcommands (`swagger`, `har`, `postman`) inherit these flags:

| Flag | Type | Default | Behavior |
| --- | --- | --- | --- |
| `--from` | `string` | `""` | **Required.** Path to the input file: Swagger 2.0 or OpenAPI 3, HAR 1.2, or a Postman Collection v2.1. |
| `--template` | `string` | `scala-sbt` | Target Gatling DSL template pack. Only `scala-sbt` is accepted. |
| `--dest` | `string` | `.` | Output directory. |
| `--package` | `string` | `com.example.perf` | Base JVM/Scala package for generated files. |
| `--if-exists` | `string` | `suffix` | [Conflict resolution strategy](templates-and-configuration.md#conflict-resolution-strategies---if-exists): `suffix`, `merge`, `skip`, `overwrite`. |
| `--init` | `bool` | `false` | Render the full `gatling/scala-sbt` project scaffold, overlay generated files into it, and make its simulations run the generated scenario. |
| `--registry` | `string` | `""` | Registry source used when `--init` is set. |
| `--values` | `string` | `""` | YAML template values file used when `--init` is set. |
| `--set` | `[]string` | `nil` | `Key=Value` template overrides used when `--init` is set. |

#### `galaxio generate swagger`

Generate Scala/sbt Gatling action, scenario, body, and value files from a Swagger 2.0 or OpenAPI 3.x specification (YAML or JSON).

**Signature**

```text
galaxio generate swagger [flags]
```

**Parameters**

Inherits all shared `generate` flags plus:

| Flag | Short | Type | Default | Accepted values |
| --- | --- | --- | --- | --- |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

Positional arguments are not accepted.

**Output**

- Warnings are written to `stderr`, each after `warning: `: the [parts of a request that are not generated](templates-and-configuration.md#what-is-not-generated), a template whose simulations do not run the generated scenario, and files skipped under `--if-exists skip`.
- `-o text` (suppressed by `--quiet`):
  ```text
  Generated <actions> action files, <scenarios> scenario files, <bodyFiles> body files in <absDest>
  Files written: <written>, skipped: <skipped>, conflicts: <conflicted>, overwritten: <overwritten>
  ```
- `-o json`:
  ```json
  {
    "template": "scala-sbt",
    "source": "./petstore.yaml",
    "destination": "/abs/path/to/out",
    "package": "com.example.perf",
    "ifExists": "suffix",
    "warnings": ["POST /profile: the form field \"address\" is an object and is not generated"],
    "init": false,
    "actions": 4,
    "scenarios": 3,
    "bodyFiles": 1,
    "filesWritten": 12,
    "filesSkipped": 0,
    "filesConflicted": 0,
    "filesOverwritten": 0
  }
  ```
  (`warnings` is omitted when empty. `actions`, `scenarios`, and `bodyFiles` count neither the files of values nor `AllScenario.scala`; the `files*` counters do, and with `--init` they count the files of the template too.)

**Errors / Exit codes**

- `0` on success.
- `2` when `--from` is empty, `--template` is not `scala-sbt`, `--if-exists` is unknown, `-o` is invalid, or positional arguments are passed.
- `1` on file read/parse/render/write error, or when `--init` targets a non-empty directory without an explicit `--if-exists` flag on the command line.

**Example**

```sh
galaxio generate swagger --from ./petstore.yaml --dest ./out --package org.example.perf -o json
```

#### `galaxio generate har`

Generate Scala/sbt Gatling source files from a HAR 1.2 JSON recording.

**Signature**

```text
galaxio generate har [flags]
```

**Parameters**

Inherits all shared `generate` flags plus:

| Flag | Short | Type | Default | Accepted values / Behavior |
| --- | --- | --- | --- | --- |
| `--include-static` | — | `bool` | `false` | Include static assets (images, CSS, JS, fonts) from the recording. |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

Positional arguments are not accepted.

**Output**

Same text and JSON structure as `galaxio generate swagger`, with an additional `"includeStatic": <bool>` field in JSON output.

**Errors / Exit codes**

Same exit code contract as `galaxio generate swagger`. Fails with `1` if `log.entries` is empty or invalid JSON.

**Example**

```sh
galaxio generate har --from ./recording.har --dest ./out --include-static
```

#### `galaxio generate postman`

Generate Scala/sbt Gatling source files from a Postman Collection v2.1 JSON export.

**Signature**

```text
galaxio generate postman [flags]
```

**Parameters**

Inherits all shared `generate` flags plus:

| Flag | Short | Type | Default | Accepted values |
| --- | --- | --- | --- | --- |
| `--output` | `-o` | `string` | `text` | `text`, `json` |

Positional arguments are not accepted.

**Output**

Same text and JSON structure as `galaxio generate swagger`.

**Errors / Exit codes**

Same exit code contract as `galaxio generate swagger`. Fails with `1` if `info.name` is empty, `info.schema` does not contain `v2.1.0`, or `item` is empty.

**Example**

```sh
galaxio generate postman --from ./collection.json --dest ./out
```

---

### `galaxio report`

Read a finished load-test run once, print its description and summary, or export legacy JSON statistics files.

**Signature**

```text
galaxio report <tool> [PATH] [flags]
```

Invoking `galaxio report` with no positional arguments and without `-o` or `--overwrite` prints help and exits `0`.

**Parameters**

| Argument / Flag | Short | Type | Default | Accepted values / Behavior |
| --- | --- | --- | --- | --- |
| `<tool>` | — | positional | required when executing | Load-test tool name. Accepted value: `gatling`. |
| `[PATH]` | — | positional | `""` (omitted) | Run directory, `simulation.log`, or results root. Omitted searches `target/gatling`. Passing an explicit empty string `""` exits `2`. |
| `--output` | `-o` | `formats` | `""` | Comma-separated export products: `stats`, `global_stats` (`yml` is reserved and exits `2`). No `-o text` or `-o json` exists. |
| `--overwrite` | — | `bool` | `false` | Replace existing selected export files; requires `-o`. |
| `--percentiles` | — | `ranks` | `50,75,95,99` | Comma-separated percentile ranks, each `> 0` and `<= 100`. Export (`-o`) requires four distinct ranks after sorting/deduplication. |
| `--bounds` | — | `low,high` | `800,1200` | Two non-negative whole-millisecond boundaries with `high > low`. |

`--output`, `--percentiles`, and `--bounds` are validated during flag parsing before `--help` or run discovery.

**Output / Errors / Defaults**

For full field definitions, supported Gatling versions, run discovery rules, JSON export schemas, terminal color/progress behavior, and exit code rules, see [Report Output Reference](report-output.md).

**Example**

```sh
galaxio report gatling target/gatling/mysim-20260906044741110
```

---

### `galaxio completion`

Generate shell autocompletion scripts for supported shells.

**Signature**

```text
galaxio completion <shell>
```

**Subcommands**

- `bash`
- `zsh`
- `fish`
- `powershell`

Each subcommand accepts `--no-descriptions` and global flags; extra positional arguments exit `2`.

**Example**

```sh
galaxio completion zsh > ~/.zsh/completion/_galaxio
```
