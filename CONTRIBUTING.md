# Contributing

## Test

```sh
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

## Speed

On every pull request the `speed` job measures `galaxio report` (printed and exported, text and binary log) on the base and on your change, on one runner. The job fails when the time, the allocations or the bytes of any of them grow by more than 15%. It shows the last release next to them, which never fails a pull request. To repeat it:

```sh
d="$(mktemp -d)"
scripts/check-speed.sh measure origin/main "$d" && scripts/check-speed.sh judge "$d"
```

If the slowdown is deliberate, say why in the pull request, label it `slower` and run the `speed` job again.
