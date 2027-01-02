# galaxio-cli Constitution

## Scope

This repository owns `galaxio`, the official command line of the Galaxio organization: its commands and their output,
the reports it computes, the projects and scripts it generates, and the channels it is installed from.

## Core Principles

### I. Command Contract

- Every operational command is a thin cobra wrapper over a
  `runX(ctx, opts) (XOutput, error)` function in `cmd/galaxio/`, one file per command,
  registered in `root.go`. The cobra layer parses and dispatches; it MUST NOT hold logic a
  test cannot reach through `runX`.
- A help-only namespace parent MAY route directly to `cmd.Help()` and define neither a
  result type, `runX`, nor `-o` until it gains operational behavior. It MUST reject
  positional arguments, expose its child commands, and inherit the root flags.
- Human output goes to stdout, diagnostics to stderr. Every operational command offers `-o`,
  and what its values name depends on what the command produces. A command that publishes one
  output in more than one encoding offers `-o text|json`; a command that chooses among
  several *products* — a report command selecting `stats`, `global_stats` or an OpenNFR
  document — names those products instead, and a name reserved for a release that has not
  shipped MUST be rejected as a usage error naming that release rather than silently
  accepted. Where a machine-readable form exists it MUST be a documented structure, never the
  text table wrapped in a string, and MUST end with a single newline. A command that publishes
  no machine-readable form yet MUST NOT invent an interim one, because a published surface is
  expensive to withdraw (Principle V).
- Exit codes are a contract: `0` success, `1` runtime failure (`RuntimeError`), `2` usage
  failure (`UsageError`). A usage error is a bad flag, argument or unknown command; anything
  that fails while executing a valid command is runtime. An error MUST name what was
  searched, read or refused, so the user can act on it.
- Experimental commands are gated through `internal/featureflags` (an environment variable
  read with `strconv.ParseBool`). A gated command that is disabled MUST exit `2` naming the
  variable that enables it, and the gate MUST be removed — not left in place — when the
  command is promoted.
- Root flags (`--verbose`, `--quiet`, `--no-color`) behave identically across commands. The
  `-o` flag is local to operational commands and MUST follow the output contract above. Its
  accepted values are part of the published surface: adding one is additive, and redefining
  or removing one is a breaking change under Principle V.

Rationale: CI jobs and scripts are the primary consumers of this binary. A stable exit-code
and output contract is what lets them be written once; the `runX` seam is what lets that
contract be tested without a terminal.

### II. Report Arithmetic Lives Here

- `galaxio report` computes its statistics in this repository, in `internal/report/`, over
  the primitives `github.com/galax-io/parsec` yields: an addressable request position, the
  bounds of a run, the outcome of every sample. `parsec` exports no count, mean, percentile,
  range or series, and this repository MUST NOT ask it to (parsec constitution v2.0.0,
  parsec#8).
- What the library owns is the definitions — what counts as a failure, what a request
  position is, where a run begins and ends. This repository MUST NOT re-derive them.
- Successful and failed samples are accumulated separately; a failure MUST NOT contribute to
  a success statistic. Counts, minimum, maximum, mean and standard deviation MUST be exact
  over the samples the source recorded. Where a bounded-memory accumulator cannot keep one of
  them exact, the command MUST refuse and say which figure it cannot stand behind, rather
  than write an estimate that reads like a measurement.
- A percentile MAY be an estimate read from a bounded-memory sketch rather than an exact
  order statistic: an exact one needs every sample or a histogram as wide as the range of
  values, and a log of any size bounds neither. An estimate MUST be deterministic — the same
  log yields the same percentiles — and every output carrying one MUST say that it is an
  estimate and how it is computed. Its estimator, the estimator's parameters and how it is
  read MUST be recorded in the feature's `research.md`, and its values for the recorded
  corpus MUST be pinned in tests, so that changing any of the three fails a test instead of
  moving printed numbers in silence. Where an estimate is known to differ from the value
  recorded at the percentile's rank, the documentation MUST say so with an example.
- A percentile of a Gatling run MUST equal the one Gatling 3.11.x and 3.12.x compute for the
  same log: `Math.round(quantile(rank / 100))` over `AVLTreeDigest(100)` of
  com.tdunning:t-digest 3.1, fed in log order. Tests MUST assert that equality on every
  recorded run, against that digest run over the log and against what Gatling 3.11.x or
  3.12.x printed where it recorded the run. The digest draws on an unseeded random
  generator, so where two of its seeds give different values for one log, either value is
  equal. Percentiles of Gatling 3.13.0 and later come from the defect of
  tdunning/t-digest#230 and are not a reference; a test MAY describe them, and the
  documentation MUST say why they differ. Where the estimator orders centroids of an equal
  mean otherwise than that digest does, a percentile MAY differ from it across a boundary
  between two runs of equal response times: a test MAY describe such a value when no
  recorded response time lies between the two and it keeps the rank rule, and the
  documentation MUST say so with an example. Every output carrying a percentile MUST say whose
  definition it is and, where it reproduces another tool's file, name the fields that can
  differ from that tool's own and why.
- Accumulation MUST work in one pass without retaining every sample: memory MUST NOT grow
  with the sample count, and a plan for a report feature states its peak-memory goal.
- What a source cannot provide is reported as absent — never as a zero, an average or a
  guess. Rendering absence is this repository's job; inventing a value is nobody's.
- Source detection is by file content, never by file name or extension; an explicit override
  flag takes precedence over detection.

Rationale: this CLI computes reports over finished logs while `parsec` supplies shared
definitions rather than aggregate implementations. Keeping report arithmetic here prevents
library consumers from inheriting CLI policy, and the honesty rules keep results comparable.
An estimate is acceptable where a measurement is unaffordable only if it says so and stays
put: a percentile that moves between two readings of one log, or between two builds without
a failing test, is not a figure anyone can write a threshold against.

### III. Tests Land With The Change (NON-NEGOTIABLE)

- Every behavior change is driven by a test that failed first, run via the verified commands in
  `.specify/memory/tdd-profile.md`: a test exists and has been observed failing, for the right
  reason, before the code that makes it pass; failure output is recorded in
  `specs/<feature>/tdd/cycle-log.md`.
- Test tasks are not optional: `tasks.md` places each behavior's test task before its
  implementation task, and the implementation task is not started until the test is red.
- Tests are never weakened, skipped, deleted, or filtered out to reach green. When a test
  and the code disagree, `spec.md` decides which is wrong.
- Every acceptance criterion in `spec.md` has at least one acceptance test that exercises the
  real entry point.
- Refactoring happens only on a green suite while keeping behavior tests intact.
- Test strength is verified, not assumed: mutation testing on the changed files where a
  mutation tool exists, and a deliberate-mutant spot check where it does not.

The test strategy has four layers; every change is tested at the lowest layer that can show it, and a behaviour a
user sees is tested at the command layer or above.

- **Unit** — one package. Standard-library `testing`, table-driven subtests, no assertion library. Golden files live
  under `testdata/` next to the package that reads them and are updated deliberately, never regenerated to make a test
  pass. A fake MAY stand in only for what no real path can reach in a unit test.
- **Command** — a whole command in process: tests drive `execute()` through `runCLI` and assert the exit code, stdout
  and stderr. A new command or flag is not done until such a test exists.
- **Integration** — behind the `integration` build tag, with real template packs, real registries, real API
  specifications and real Gatling logs. Nothing is mocked here; a test whose resource is unavailable `t.Skip`s with a
  reason rather than fake it.
- **End-to-end** — the built binary run as a process against real input. Every command a user runs in CI SHOULD have
  one; today only `report` has.
- The race detector is always on: `go test -race ./...` is the CI command. Coverage is gated at 80% for the module;
  a change that takes the module below the floor MUST NOT merge.
- A bug fix MUST include a regression test that fails without the fix.
- Generated code (Scala from swagger, HAR and Postman) is tested against golden output, and a template or generator
  change that alters what a user receives MUST update the golden file in the same change.

Rationale: the CLI's value is that a rendered project compiles and a generated script runs.
#45 and #46 — a rendered project that did not compile, a wrapper without its executable bit —
were exactly the class of defect a golden test catches and a unit test does not.

### IV. Minimal, Explicit Dependencies

- `go.mod` is dependency truth: `go mod tidy` MUST leave the tree unchanged, and `main`
  carries no `replace` directive.
- Adding or upgrading a module requires asking first. A plan that introduces one names it,
  explains why the standard library or an existing dependency is insufficient, and records
  the decision in `research.md`. Direct dependencies at ratification: `spf13/cobra`,
  `pb33f/libopenapi`, `gopkg.in/yaml.v3`.
- Licence compatibility is part of the decision. This repository is GPL-2.0-or-later, moved
  from GPL-2.0-only by the maintainer on 2027-01-02: copyleft stays, and an Apache-2.0 module
  may be imported, a build that includes it being distributed under version 3. A module under a
  licence the FSF treats as incompatible with GPL version 3 MUST NOT be imported.
- The binary is static (`CGO_ENABLED=0`) and ships in a distroless image; a dependency that
  needs cgo or a runtime library is out unless the plan shows how the image still works.

Rationale: every module here becomes part of a binary users install from a shell script and
a container they run in CI; its licence, its CVEs and its size are theirs the moment it lands.

### V. Published Surfaces Are Compatibility-Sensitive

- The public surface is what users and scripts depend on: command names, flags and their
  defaults, exit codes, the `-o json` structures, the template manifest (`galaxio-template.yaml`)
  and registry schema (`schemas/galaxio-registry.schema.json`), the shape of generated
  Scala and rendered projects, and the distribution contract of Principle VIII.
- Changing any of them in a way that breaks an existing invocation, a parseable output or a
  published pack is a breaking change: it MUST be called out in the spec and approved before
  implementation, and it is released as a breaking change, never inside a feature or a fix.
- Deprecate before removing: a superseded command or flag keeps working for at least one
  minor release and prints a deprecation notice naming its replacement on stderr.
- Every command and flag is documented in `README.md` in the same change that adds or changes it.

Rationale: `galaxio` is invoked from Jenkins, GitLab and shell scripts that nobody in this
repository can see. A renamed flag breaks them long after the release that caused it.

### VI. Idiomatic, Simple Go

- Errors are values: functions return `error`, callers wrap with `%w` and inspect with
  `errors.Is` and `errors.As`. `UsageError` and `RuntimeError` are the only two the command
  layer distinguishes; everything else is wrapped into one of them at the boundary. `panic`
  and `recover` MUST NOT be used for control flow.
- No dead code, no duplicated code, no speculative abstraction: build what the current spec
  needs. Three similar lines beat a premature helper.
- Follow the conventions already in the codebase before adding a new one; a new convention
  is named in the plan and applied consistently in the change that introduces it.
- **Documentation-only comments:** Code comments MUST be used strictly for documentation
  attached to packages or declarations (public API docs, docstrings, generated or contract
  documentation) and mandatory tool directives (`// Deprecated:`, `//nolint:` with reason,
  `//go:`, `# shellcheck disable=`, action SHA version pins, or compiler-warning suppressions).
  Explanatory comments inside function, method, or test bodies — whether explaining what or
  why, or excusing hacks, workarounds, or unclear code — are FORBIDDEN: fix the underlying
  code or design so it is self-explanatory. Where code you change holds such a comment, remove
  it and rework the code it excuses.

Rationale: a CLI is read by every contributor who adds a command and by every user who
debugs one; predictable Go keeps both fast.

### VII. Agent Skills

- Agents working here use the Go skills of `samber/cc-skills-golang` — `golang-how-to` chooses which apply to a task —
  and the `galaxio-gatling` skills of `galax-io/ai-plugins` for template packs, generated Scala and Gatling versions.
  A run installs both; how, and at which version, is configuration and not said here.
- Where a skill and this constitution disagree, the constitution is followed and the disagreement is recorded in the
  feature's `research.md`. A skill never justifies a dependency, a layout change, a weakened gate or a lowered coverage
  floor. An unavailable skill blocks nothing: the principles above say the same in less detail.

Rationale: a skill is how a change is got right the first time; a version named here would only go stale.

### VIII. One Official CLI, Every Channel

- `galaxio` is the organization's one official CLI. A utility the organization gives its users is a command of
  `galaxio`; it MUST NOT ship as a command-line tool of its own.
- A release publishes one version to every channel: the archives and `checksums.txt` of the GitHub Release, which
  `scripts/install.sh` and `galaxio update` read, the Go module, and the Docker image `galaxioteam/galaxio`. A release
  missing a channel is not finished.
- The image is also a source to copy from: the binary is static and stands at `/usr/local/bin/galaxio`, so a user's own
  image takes it with `COPY --from=galaxioteam/galaxio:<version>`. Its path, the image name, the archive names and the
  installer's variables are published surface (Principle V).
- A command MUST work inside a container, with no terminal; one that needs something the container may lack, such as a
  home directory, names it in its error.

Rationale: users find every utility in one place and at one version, on a laptop, in CI and inside their own image.

## Governance

- This constitution supersedes every other practice document in the repository; `AGENTS.md`
  MUST agree with it, and where the two conflict this document wins.
- It is changed by a pull request that the maintainer merges.
- Versioning: MAJOR — a principle is removed or redefined incompatibly; MINOR — a principle is
  added or materially expanded; PATCH — wording with no change of meaning.
- A plan's Constitution Check names only the principles the change touches.

**Version**: 4.3.0 | **Ratified**: 2026-09-02 | **Last Amended**: 2027-01-02
