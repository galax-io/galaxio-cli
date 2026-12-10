# About the architecture

`galaxio` compiles to a single static binary for CI pipelines, local development, and containers. The codebase separates command parsing, template resolution, API code generation, and log analysis into distinct packages so you can change and test each part on its own.

## System context

```mermaid
C4Context
  title System Context — galaxio CLI
  Person(engineer, "Performance Engineer", "Scaffolds load-test projects, generates Gatling scripts, and inspects finished runs")
  System(galaxio, "galaxio CLI", "Static Go CLI binary for scaffolding, code generation, and run reporting")
  System_Ext(registries, "Template Registries & Packs", "GitHub repositories or local directories hosting manifests and Go templates")
  System_Ext(releases, "GitHub Releases", "Hosts versioned binary archives and SHA-256 checksums for self-update")
  System_Ext(gatling, "Gatling & Build Tools", "Compiles generated Scala/sbt projects and produces simulation.log runs")
  Rel(engineer, galaxio, "Invokes from terminal or CI")
  Rel(galaxio, registries, "Fetches registries, packs, and templates", "HTTPS / local fs")
  Rel(galaxio, releases, "Downloads verified binary updates", "HTTPS")
  Rel(galaxio, gatling, "Generates Scala/sbt sources for and reads simulation.log from")
```

Because `galaxio` deploys as a single executable (on a workstation or inside a `gcr.io/distroless/static-debian12:nonroot` container), it needs no separate runtime services or databases.

## Why the CLI layer stays thin

Operational commands in `cmd/galaxio/` are thin Cobra wrappers. `generate` and `report` call `runX(ctx, opts)` functions (`runGenerateSwagger`, `runGenerateHAR`, `runGeneratePostman`, `runReport`), while `doctor`, `template`, `update`, and `version` call `internal/` packages directly from `RunE`. Cobra handles flag parsing, positional argument counts, and help text, and command execution returns typed `UsageError` or `RuntimeError` values.

CI scripts and shell wrappers depend on predictable exit codes (`0` for success, `1` for runtime failure, `2` for usage errors) and strict separation between `stdout` (command output and `-o json`) and `stderr` (errors, warnings, `[verbose]` logs, and live progress). Routing commands through `execute()` lets the test suite run commands end-to-end without spawning subprocesses or needing an interactive terminal.

First, `galaxio report` validates `-o`, `--percentiles`, and `--bounds` inside custom flag setters rather than inside Cobra's `RunE`. Cobra handles `--help` before reaching `RunE`, so validating during flag parsing rejects an invalid flag value with exit `2` even when `--help` is also passed. Second, Cobra's built-in `completion` and `help` subcommands are registered explicitly during root command setup so their argument validators return `UsageError` consistently.

## Why `parsec` and `galaxio-cli` stay separate

Log parsing and run reporting cross a repository and license boundary:

- `github.com/galax-io/parsec` (`MIT` license) owns the Gatling `simulation.log` readers (text and binary codecs), format detection, version policy, and primitives such as sample outcomes, request positions, and run bounds.
- `galaxio-cli` (`GPL-2.0-only` license) owns statistical aggregation (`internal/report/`), formatting, terminal behavior, and legacy JSON exports (`internal/report/legacy/`).

Keeping aggregate arithmetic out of `parsec` prevents library consumers from inheriting CLI policies such as percentile estimation choices, rounding rules, or exit-code conventions. Licensing `parsec` under `MIT` (which the FSF classifies as GPLv2-compatible) lets the `GPL-2.0-only` CLI depend on it without relicensing either project. The `GPL-2.0-only` constraint also governs dependency selection across the codebase. Libraries under licenses incompatible with GPLv2 (such as `Apache-2.0`) are avoided, and the static build (`CGO_ENABLED=0`) keeps the distroless container free of C runtime libraries.

## How code generation and templates fit together

`galaxio generate` separates input parsing from output rendering with an intermediate representation (`internal/codegen/ir.go`). The Swagger/OpenAPI (`pb33f/libopenapi`), HAR 1.2, and Postman v2.1 parsers convert requests, groups, headers, parameters, bodies, and auth schemes into a shared model. An embedded `scala-sbt` template renderer then writes Gatling actions, scenarios, and JSON body files from the shared model.

When `--init` is passed, `generate` combines code generation with `internal/templatecatalog`. First, it renders the `gatling/scala-sbt` project skeleton into a temporary directory. Second, it remaps the generated `cases/`, `scenarios/`, and `resources/` paths into standard sbt test directories (`src/test/scala/...` and `src/test/resources/`). Third, it writes the combined files to the destination using the `--if-exists` option (`suffix`, `merge`, `skip`, or `overwrite`). Using `suffix` as the default prevents repeated runs from overwriting handwritten Scala edits.
