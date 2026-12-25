# galaxio-cli — Agent Guide

`galaxio`, the official command line of the Galaxio organization: the one place for the utilities it gives its users. Today it scaffolds load-test projects from templates, generates Gatling scripts from API specifications, and reports on finished runs.

## Role

Principal Engineer: Go, cobra command-line design, code generation from API specifications, load-test result reporting. The principles of this repository are in `.specify/memory/constitution.md`.

## Stack

Go 1.27, spf13/cobra, pb33f/libopenapi, gopkg.in/yaml.v3; standard-library testing only, table-driven with golden files; goreleaser and a distroless image

## Commands

```bash
# hooks         scripts/install-hooks.sh once per clone (brew install lefthook shfmt); the hook runs lefthook.yml, CI checks the same
# test          go test ./...
# release-check test -z "$(gofmt -l .)" && go vet ./...
# release-check go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...
# release-check go mod tidy && git diff --exit-code -- go.mod go.sum
# release-check go build -trimpath -o /dev/null ./cmd/galaxio
# release-check f="$(mktemp)" && go test -race -coverprofile="$f" ./... && go tool cover -func="$f" | awk '/^total:/ { t = $3 + 0 } END { if (t < 80) { print "coverage " t "% is below 80%"; exit 1 } }'
# release-check rc=0; for t in scripts/*_test.sh .githooks/*_test.sh; do bash "$t" || rc=1; done; [ "$rc" = 0 ]
# release-check go test -tags=integration -race -count=1 ./...
# integration   go test -tags=integration ./...
```

A change is done when the tests above pass and the jobs of `lefthook.yml`, the formatters and linters, find nothing; run them by hand where the hook does not run. The `# release-check` lines are what the release checks besides: run one when the change touches what it checks.

## Structure

cmd/galaxio/ -> one file per command, registered in root.go; internal/codegen/ -> parsers and Scala renderers for swagger, HAR and Postman; internal/templatecatalog/ -> template registry client; internal/featureflags/ -> environment gate for experimental commands; internal/buildinfo/ -> version embedding

## Architecture

Each command is a thin cobra wrapper over a runX(ctx, opts) (XOutput, error) function; human output goes to stdout and diagnostics to stderr; every operational command offers -o, whose values are text|json where the command encodes one output and the product names where it selects among several; usage errors exit 2 and runtime errors 1 via UsageError and RuntimeError.

## Test Model

The test strategy is the constitution's Principle III; this is how each layer runs.

| Layer | What it covers | Run |
|---|---|---|
| unit | one package: table-driven subtests, golden files under `testdata/` | `go test ./...` |
| command | a whole command in process: `execute()` through `runCLI`, exit code, stdout and stderr | `go test ./cmd/galaxio/...` |
| integration | real template packs, registries, API specifications and Gatling logs, behind the `integration` build tag | `go test -tags=integration ./...` |
| end-to-end | the built binary run as a process (`buildGalaxio`); today only `report` | `go test -tags=integration ./cmd/galaxio/...` |

The race detector is always on in CI; the coverage floor is 80 percent.

## Boundaries

**Always:** preserve backward compat for published public APIs and any downstream consumers. `go.mod` = dependency truth, `.github/workflows/` = CI/release truth.

**Ask first**, when the task or its spec does not already say so: a new or upgraded dependency, a breaking change of a published API or a serialized format, a change of how a release is built or published, a licence change. Others depend on these, and a published version cannot be taken back. With no one to answer, leave that part undone and say so in the answer.

**Never:** write explanatory comments inside function, method, or test bodies (comments are strictly for package/declaration documentation and mandatory tool directives); when changing code that holds such a comment, remove it and rework the code it excuses.

## Distribution

One version, the same binary in every channel; how users install it is in `docs/how-to/install-and-update.md`.

| Channel | For |
|---|---|
| `scripts/install.sh`, archives of the GitHub Release (Linux, macOS, Windows; amd64, arm64), `galaxio update` | a user's machine |
| `go install github.com/galax-io/galaxio-cli/cmd/galaxio@latest` | a machine with Go |
| Docker image `galaxioteam/galaxio` (linux/amd64) | CI, no installation |
| `COPY --from=galaxioteam/galaxio:<version> /usr/local/bin/galaxio /usr/local/bin/galaxio` | your own image: the binary is static and needs nothing else in it |

## Release

The maintainer releases from `galax-io/galaxio-sdlc-backlog` with `scripts/release.sh galaxio-cli [vX.Y.Z]`: with no
version given, `git-cliff --bumped-version` computes it from the conventional commits (`cliff.toml`); a patch is tagged
on `release/X.Y.0` after a cherry-pick. A tag starts the `release.yml` of the commit it names, so a `release/X.Y.0` cut before
this workflow had its tag trigger gets `release.yml` and `scripts/release-artifacts.sh` cherry-picked first. It requires the checks of `ci.yml` green on the commit it tags; every
`# release-check` line of this file runs there.

The pushed `vX.Y.Z` tag starts `release.yml`: it makes the draft GitHub Release with git-cliff's notes, attaches the
GoReleaser files, publishes the release and pushes the Docker image. A publication that did not finish is started
again by hand: `release.yml` with the existing tag.
