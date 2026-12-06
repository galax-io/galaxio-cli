---
detected_at: 301fd4c
ecosystems: [go, shell]
default: go
stacks:
  go:
    cwd: .
    runner: testing
    single: null
    file: 'go test -race -count=1 -v "./$(dirname "{file}")"'
    suite: "go test -race ./..."
    watch: null
    coverage: 'f="$(mktemp)" && go test -race -coverprofile="$f" ./... >/dev/null && go tool cover -func="$f" | tail -n 1; rc=$?; rm -f "$f"; exit $rc'
    mutation: null
    acceptance: null
    property: null
    contract: null
    approval: null
    test_glob: "**/*_test.go"
    exemplar:
      unit: cmd/galaxio/root_test.go
      acceptance: cmd/galaxio/report_integration_test.go
    helpers:
      - internal/report/reporttest/replay.go
      - internal/report/reporttest/mock.go
  shell:
    cwd: .
    runner: bash
    single: null
    file: "bash {file}"
    suite: 'rc=0; for t in scripts/*_test.sh .githooks/*_test.sh; do bash "$t" || rc=1; done; [ "$rc" = 0 ]'
    watch: null
    coverage: null
    mutation: null
    acceptance: null
    property: null
    contract: null
    approval: null
    test_glob: "{scripts,.githooks}/*_test.sh"
    exemplar:
      unit: scripts/check-speckit_test.sh
    helpers: []
verified: [file, suite, coverage]
suite_baseline: green
suite_seconds: 45
---

# TDD Stack Profile

## Conventions to match

### Go (`cwd: .`)

- Tests use standard-library `testing` with table-driven `t.Run` subtests and NO assertion library (Constitution Principle III).
- Command tests drive `execute(args, &stdout, &stderr)` via `runCLI` in `cmd/galaxio/root_test.go` and assert exit codes (`0` OK, `1` RuntimeError, `2` UsageError), stdout, and stderr. Golden files live under `testdata/` beside the package that reads them.
- Integration tests sit behind `//go:build integration` (`cmd/galaxio/report_integration_test.go`, `internal/report/etalon_integration_test.go`, `internal/templatecatalog/integration_test.go`). Shared report streaming/replay and mock HTTP server helpers live in `internal/report/reporttest/replay.go` (`Split`, `Replay`) and `internal/report/reporttest/mock.go` (`Mock`).
- Coverage floor: `80.0%` total across the module (enforced in `.github/workflows/ci.yml` via `go tool cover -func`).
- Exemplars: `cmd/galaxio/root_test.go` (command & table-driven unit tests), `cmd/galaxio/report_integration_test.go` (binary-level integration test).

### Shell (`cwd: .`)

- Scripts under `scripts/` and `.githooks/` are verified by hermetic bash suites (`scripts/check-speckit_test.sh`, `scripts/dependabot_workflow_test.sh`, `scripts/docker_dependencies_test.sh`, `scripts/install_test.sh`, `scripts/license_surface_test.sh`, `scripts/release-artifacts_test.sh`, `scripts/release-phase_test.sh`, `scripts/release_workflow_test.sh`, `.githooks/post-checkout_test.sh`).
- Exemplar: `scripts/check-speckit_test.sh`.

## Notes and constraints

- **Observed baselines (green):** Go unit suite passed (`22s` warm uncached `-count=1`; `82s` initial run downloading `go1.27.1` toolchain); coverage check passed (`87.4%` total statements against the `80.0%` floor); all `8` tested shell suites under `scripts/*_test.sh` + `.githooks/*_test.sh` passed (`23s`, exit `0`). Combined warm suite time (`22s` Go + `23s` shell) = `45s`; per-cycle package runs (`go test -race -count=1 ./<pkg>`) finish in ~`1–2s` (with `internal/report` taking ~`19s`).
- **Go `single: null` and package-scoped `file`:** Go compiles a package rather than an isolated `*_test.go` file, so `file` targets `./$(dirname "{file}")`. When `go test -run '^NonExistent$'` matches zero tests, it prints `testing: warning: no tests to run` and **exits 0**, so `single` is recorded as `null` and the inner loop runs the file's package via `file:`. Targeted manual runs can still use `-run '^TestName$'` while checking `=== RUN` in output (`TestEnabled` passed cleanly).
- **Unverified integration runner (`acceptance: null`):** Integration tests (`go test -tags=integration -race -count=1 ./...`) exist in `cmd/galaxio/report_integration_test.go` and `internal/report/etalon_integration_test.go`, but CI sets up JDK 17 and fetches t-digest jars via `./.github/actions/tdigest-jars` to run them; therefore `acceptance` was not verified locally and is recorded as `null`.
- **Shell `single: null`:** Bash test suites execute whole files via `file: bash {file}`.
- **Missing capabilities (`null`):** No automated mutation runner (`gremlins` / `go-mutesting`) and no property-based library (`rapid` / `gopter`) in `go.mod`. Use deliberate-mutant spot checks and boundary example tests during verification.
