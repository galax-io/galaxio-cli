# About the architecture

`galaxio` is built as a single static command-line binary designed primarily for CI pipelines, local developer workflows, and containerized execution. Its internal structure separates command-line parsing, template resolution, API code generation, and load-test log analysis so that each subsystem can evolve and be tested independently.

## System Context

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

Because `galaxio` deploys as a single executable unit (either directly on a workstation or inside a `gcr.io/distroless/static-debian12:nonroot` container), there are no separate runtime services or databases to coordinate.

## Why the CLI layer stays thin

Operational commands in `cmd/galaxio/` are structured as thin Cobra wrappers: `generate` and `report` delegate to `runX(ctx, opts)` functions (`runGenerateSwagger`, `runGenerateHAR`, `runGeneratePostman`, `runReport`), while `doctor`, `template`, `update`, and `version` call `internal/` packages directly from `RunE`. Cobra handles flag parsing, positional argument counts, and help rendering, while command execution returns typed `UsageError` or `RuntimeError` values.

This split exists because CI scripts and shell wrappers depend on predictable exit codes (`0` for success, `1` for runtime failure, `2` for usage errors) and clean separation between `stdout` (data and machine-readable `-o json`) and `stderr` (errors, warnings, `[verbose]` logs, and live progress). Routing CLI invocation through `execute()` lets the test suite drive commands end-to-end without spawning subprocesses or requiring an interactive terminal.

Two details follow from that contract. First, `galaxio report` validates `-o`, `--percentiles`, and `--bounds` inside custom flag setters rather than inside Cobra's `RunE`. Cobra answers `--help` before reaching `RunE`, so validating during flag parsing ensures an invalid flag value is rejected with exit `2` even when `--help` is also present. Second, Cobra's built-in `completion` and `help` subcommands are materialized during root command setup so their argument validators can be wrapped in `UsageError` consistently.

## Why `parsec` and `galaxio-cli` stay separate

Log parsing and run reporting cross a repository and license boundary:

- **`github.com/galax-io/parsec`** (`MIT` license) owns the low-level Gatling `simulation.log` readers (text and binary codecs), format detection, version policy, and canonical primitives such as sample outcomes, request positions, and run bounds.
- **`galaxio-cli`** (`GPL-2.0-only` license) owns all statistical aggregation (`internal/report/`), formatting, terminal behavior, and legacy JSON exports (`internal/report/legacy/`).

Keeping aggregate arithmetic out of `parsec` prevents library consumers from inheriting CLI-specific policies such as percentile estimation choices, rounding rules, or exit-code conventions. At the same time, licensing `parsec` under `MIT` (which the FSF classifies as GPLv2-compatible) lets the `GPL-2.0-only` CLI depend on it without relicensing either project. That same `GPL-2.0-only` constraint governs dependency selection across the codebase: libraries under licences incompatible with GPLv2 (such as `Apache-2.0`) are avoided, and the static build (`CGO_ENABLED=0`) keeps the distroless container free of C runtime libraries.

## How code generation and templates fit together

`galaxio generate` decouples input formats from output rendering using an intermediate representation (`internal/codegen/ir.go`). The Swagger/OpenAPI (`pb33f/libopenapi`), HAR 1.2, and Postman v2.1 parsers each normalize requests, groups, headers, parameters, bodies, and auth schemes into that shared model, which a single embedded `scala-sbt` template renderer turns into Gatling actions, scenarios, and JSON body files.

When `--init` is passed, `generate` bridges code generation and `internal/templatecatalog`: it first materializes the `gatling/scala-sbt` project skeleton into a temporary directory, remaps generated `cases/`, `scenarios/`, and `resources/` paths into standard sbt test source directories (`src/test/scala/...` and `src/test/resources/`), and applies the chosen `--if-exists` conflict strategy (`suffix`, `merge`, `skip`, or `overwrite`) when writing to the destination. Using `suffix` as the default ensures repeated generation never silently discards handwritten Scala edits.
