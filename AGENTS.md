# galaxio-cli — Agent Guide

`galaxio`, the official command line of the Galaxio organization: the one place for the utilities it gives its users. Today it scaffolds load-test projects from templates, generates Gatling scripts from API specifications, and reports on finished runs.

## Role

Principal Engineer: Go, cobra command-line design, code generation from API specifications, load-test result reporting. The principles of this repository are in `.specify/memory/constitution.md`.

## Stack

Go 1.27, spf13/cobra, pb33f/libopenapi, gopkg.in/yaml.v3; standard-library testing only, table-driven with golden files; goreleaser and a distroless image

## Structure

cmd/galaxio/ -> one file per command, registered in root.go; internal/codegen/ -> parsers and Scala renderers for swagger, HAR and Postman; internal/templatecatalog/ -> template registry client; internal/featureflags/ -> environment gate for experimental commands; internal/buildinfo/ -> version embedding

## Architecture

Each command is a thin cobra wrapper over a runX(ctx, opts) (XOutput, error) function; human output goes to stdout and diagnostics to stderr; every operational command offers -o, whose values are text|json where the command encodes one output and the product names where it selects among several; usage errors exit 2 and runtime errors 1 via UsageError and RuntimeError.

## Go skills

Before writing, reviewing, debugging or refactoring Go here, load `golang-how-to` of [`cc-skills-golang`](https://github.com/samber/cc-skills-golang), then the skills it names for the task. This file and the constitution win over a skill. A session without these skills says so in its answer.

## Test Model

The test strategy is the constitution's Principle III; this is what each layer covers.

| Layer | What it covers |
|---|---|
| unit | one package: table-driven subtests, golden files under `testdata/` |
| command | a whole command in process: `execute()` through `runCLI`, exit code, stdout and stderr |
| integration | real template packs, registries, API specifications and Gatling logs, behind the `integration` build tag |
| end-to-end | the built binary run as a process (`buildGalaxio`); today only `report` |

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
this workflow had its tag trigger gets `release.yml` and `scripts/release-artifacts.sh` cherry-picked first. It requires the checks of `ci.yml` green on the commit it tags.

The pushed `vX.Y.Z` tag starts `release.yml`: it makes the draft GitHub Release with git-cliff's notes, attaches the
GoReleaser files, publishes the release and pushes the Docker image. A publication that did not finish is started
again by hand: `release.yml` with the existing tag.
