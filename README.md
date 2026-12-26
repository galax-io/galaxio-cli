# galaxio-cli

[![CI](https://github.com/galax-io/galaxio-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/galax-io/galaxio-cli/actions/workflows/ci.yml)
[![Coverage](https://codecov.io/gh/galax-io/galaxio-cli/branch/main/graph/badge.svg)](https://codecov.io/gh/galax-io/galaxio-cli)
[![Latest Release](https://img.shields.io/github/v/release/galax-io/galaxio-cli?sort=semver)](https://github.com/galax-io/galaxio-cli/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/galax-io/galaxio-cli)](https://goreportcard.com/report/github.com/galax-io/galaxio-cli)
[![License](https://img.shields.io/github/license/galax-io/galaxio-cli)](https://github.com/galax-io/galaxio-cli/blob/main/LICENSE)<br>
[![Docker Hub](https://shieldcn.dev/badge/dynamic/json.png?url=https%3A%2F%2Fapi.github.com%2Frepos%2Fgalax-io%2Fgalaxio-cli%2Freleases%2Flatest&query=%24.tag_name&label=docker&logo=docker)](https://github.com/galax-io/galaxio-cli/releases)
[![Utility Size](https://shieldcn.dev/badge/utility%20size-5.8%20MB.png)](https://github.com/galax-io/galaxio-cli/releases/latest)
[![Image Size](https://shieldcn.dev/docker/size/galaxioteam/galaxio.png)](https://hub.docker.com/r/galaxioteam/galaxio)

`galaxio` is a CLI for Gatling performance testing workflows. It scaffolds load-test projects from templates, generates Gatling Scala/sbt scripts from API specifications and traffic recordings, and summarizes finished Gatling runs.

## Documentation

Browse the full documentation under [docs/](docs/README.md):

- **[Tutorials](docs/tutorials/README.md)** — Step-by-step lessons that walk through building `galaxio`, rendering a local template, generating Gatling scripts, and inspecting a run using bundled repository fixtures.
- **[How-to guides](docs/how-to/README.md)** — Goal-oriented recipes for installation, custom registries, API code generation, and CI reporting.
- **[Reference](docs/reference/README.md)** — Authoritative specifications for every CLI command, flag, exit code, manifest schema, and report output format.
- **[Explanation](docs/explanation/README.md)** — Architectural boundaries (`parsec` vs `galaxio-cli`), single-pass streaming design, and why percentile estimates match Gatling 3.11 rather than 3.13+.

## Quick Install

Install the latest release on macOS or Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/galax-io/galaxio-cli/main/scripts/install.sh | sh
```

Or install with Go `1.27.5+` on any supported platform (macOS, Linux, Windows `amd64`/`arm64`):

```sh
go install github.com/galax-io/galaxio-cli/cmd/galaxio@latest
```

Or run the distroless Docker image (`galaxioteam/galaxio`):

```sh
docker run --rm -v "$PWD":/work -w /work galaxioteam/galaxio:latest --help
```

See [How to install and update galaxio](docs/how-to/install-and-update.md) for `PATH` setup, Windows archives, checksum verification, shell completions, and troubleshooting.

## Commands and Flags Overview

Global flags apply to every command: `--no-color` (or `NO_COLOR`), `-v`/`--verbose`, `-q`/`--quiet` (mutually exclusive with `--verbose`), `-h`/`--help`, and `--version` on the root command.

| Command | Purpose | Key flags | Reference |
| --- | --- | --- | --- |
| `galaxio template list` | List templates from a registry | `--registry`, `-o text\|json` | [CLI Reference](docs/reference/cli.md#galaxio-template-list) |
| `galaxio template init <template>` | Render a project from a template | `-d`/`--destination`, `--registry`, `--values`, `--set`, `--overwrite`, `-o text\|json` | [CLI Reference](docs/reference/cli.md#galaxio-template-init) |
| `galaxio template configure` | Show or save persistent registry settings | `--registry`, `--show` | [CLI Reference](docs/reference/cli.md#galaxio-template-configure) |
| `galaxio template validate <source>` | Validate a template pack and its templates | `-o text\|json` | [CLI Reference](docs/reference/cli.md#galaxio-template-validate) |
| `galaxio template clear-cache` | Remove cached remote template archives | Global flags only | [CLI Reference](docs/reference/cli.md#galaxio-template-clear-cache) |
| `galaxio generate swagger` | Generate Gatling scripts from Swagger 2.0 / OpenAPI 3.x | `--from`, `--template`, `--dest`, `--package`, `--if-exists`, `--init`, `--registry`, `--values`, `--set`, `-o text\|json` | [CLI Reference](docs/reference/cli.md#galaxio-generate-swagger) |
| `galaxio generate har` | Generate Gatling scripts from a HAR 1.2 recording | Same as `swagger`, plus `--include-static` | [CLI Reference](docs/reference/cli.md#galaxio-generate-har) |
| `galaxio generate postman` | Generate Gatling scripts from a Postman v2.1 collection | Same as `swagger` | [CLI Reference](docs/reference/cli.md#galaxio-generate-postman) |
| `galaxio report <tool> [PATH]` | Read a finished run, summarize it, or export legacy JSON | `-o stats,global_stats` (`yml` reserved), `--overwrite`, `--percentiles`, `--bounds` | [Report Output Reference](docs/reference/report-output.md) |
| `galaxio doctor` | Verify CLI config and template registry access | `--registry`, `-o text\|json` | [CLI Reference](docs/reference/cli.md#galaxio-doctor) |
| `galaxio update` | Self-update binary from GitHub Releases | `--repo`, `--version`, `--dry-run`, `-o text\|json` | [CLI Reference](docs/reference/cli.md#galaxio-update) |
| `galaxio version` | Print binary version, commit, and build date | `-o text\|json` | [CLI Reference](docs/reference/cli.md#galaxio-version) |
| `galaxio completion <shell>` | Generate completion script (`bash`, `zsh`, `fish`, `powershell`) | `--no-descriptions` | [CLI Reference](docs/reference/cli.md#galaxio-completion) |

## Reporting Ecosystem and Estimates

Galaxio separates low-level log parsing from CLI reporting:

- [`parsec`](https://github.com/galax-io/parsec) (`MIT`) is the result-primitives library that reads Gatling text (`3.11.5`–`3.12.0`) and binary (`3.13.1`–`3.15.1`) `simulation.log` files by content; versions below `3.11.5`, `3.13.0`, and non-release version strings are refused, and versions above each format's verified range are read with a warning.
- `galaxio report gatling` reads a log in one bounded-memory pass, prints exact counts, min, max, mean, and population standard deviation, and estimates percentiles deterministically using `github.com/caio/go-tdigest/v5` (compression `100`, matching Gatling `3.11.x`–`3.12.x`).

**Percentile notes:**

- Gatling `3.13.0+` differs due to [tdunning/t-digest#230](https://github.com/tdunning/t-digest/issues/230) (on a recorded Gatling `3.13.1` run, Gatling printed `1072` ms for p95 where Gatling 3.11's digest and `galaxio` give `1427` ms).
- Because the quantile interpolates between centroids, a percentile can fall between recorded values (`1427` ms when no request took `8`–`1501` ms and the rank sample took `1502` ms; see [caio/go-tdigest#42](https://github.com/caio/go-tdigest/pull/42)).
- Across boundaries of equal response times or between `arm64` and `amd64` builds, rare `1` ms differences can occur (`5` ms vs `6` ms on one live `3.11.5` failed-request p75).

See [About reporting, percentiles, and Gatling compatibility](docs/explanation/reporting-and-percentiles.md) and the [Report Output Reference](docs/reference/report-output.md) for full details.

## Environment Variables and Exit Codes

- **Environment variables**: `GALAXIO_CONFIG` (default `~/.galaxio/config.yaml`), `GALAXIO_CACHE_DIR` (default `galaxio/templates` under `~/Library/Caches` on macOS, `$XDG_CACHE_HOME` or `~/.cache` on Linux, or `%LocalAppData%` on Windows), `NO_COLOR`.
- **Exit codes**: `0` success, `1` runtime failure while executing a valid command, `2` usage error (invalid flags, arguments, or commands).

## Build From Source

```sh
git clone https://github.com/galax-io/galaxio-cli.git
cd galaxio-cli
go build -o bin/galaxio ./cmd/galaxio
go test ./...
go test -tags=integration ./...               # integration and end-to-end: real packs, registries and logs
go test -tags=integration ./cmd/galaxio/...   # end-to-end alone: the built binary run as a process
```

CI also runs the following; run one by hand when your change touches what it checks:

```sh
go test -race -coverprofile=coverage.out ./... && go tool cover -func=coverage.out | tail -1   # at least 80%
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...
go mod tidy && git diff --exit-code -- go.mod go.sum
for t in scripts/*_test.sh .githooks/*_test.sh; do bash "$t" || break; done   # the shell suites; they need jq
```

To work on it, turn the hooks on once per clone: `brew install lefthook shfmt`, then `scripts/install-hooks.sh`. The commit hook runs the jobs of `lefthook.yml`, and CI runs the same. The image, the install and the build of an automated run are in `.ai-sdlc/verification.yaml`, its tests in `.specify/memory/tdd-profile.md`.

## Releases and Contributing

Release notes are published on [GitHub Releases](https://github.com/galax-io/galaxio-cli/releases); there is no `CHANGELOG.md` in this repository. Pull requests target `main` from short-lived branches.

## License

`galaxio-cli` is licensed under the GNU General Public License, version 2 only (`GPL-2.0-only`); see [LICENSE](LICENSE).

The [`parsec`](https://github.com/galax-io/parsec) result-primitives library is separately licensed under `MIT`, which is compatible with `GPL-2.0-only`.
