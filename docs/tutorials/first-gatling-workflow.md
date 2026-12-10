# Your first workflow with galaxio

In the steps below, you build `galaxio` from source, validate and render a local template pack, generate Gatling Scala scripts from a Swagger specification, and summarize and export a finished Gatling run. Every step uses example files bundled in the repository, so all commands run offline.

## Prerequisites

You need:

- Git and Go `1.27.1` or later
- A local clone of `galax-io/galaxio-cli`, with your terminal open at the repository root

## 1. Build `galaxio` and prepare a workspace

Create a temporary directory outside the repository and build the `galaxio` binary into it:

```sh
mkdir -p /tmp/galaxio-tutorial
go build -o /tmp/galaxio-tutorial/galaxio ./cmd/galaxio
```

Check the binary version to confirm the build works:

```sh
/tmp/galaxio-tutorial/galaxio version
```

The output prints your local build version, commit hash, and build timestamp:

```text
galaxio 0.0.0-20261206185707-88f0e4531f7d (commit 88f0e4531f7d, built 2026-12-06T18:57:07Z)
```

## 2. Validate and render a local template

Validate the example template pack to confirm its manifests pass schema checks before rendering files:

```sh
/tmp/galaxio-tutorial/galaxio template validate local:examples/templates/packs/basic
```

The command prints:

```text
Template pack local:examples/templates/packs/basic is valid
```

List the templates in the local example registry:

```sh
/tmp/galaxio-tutorial/galaxio template list --registry local:examples/templates/registry
```

`template list` groups templates by pack and prints their names and versions:

```text
Pack: examples
Pack version: 0.1.0
Source: local:examples/templates/packs/basic
Template  Version  Description
service   0.1.0    Minimal service skeleton rendered from local files
```

Render `examples/service` into the temporary directory with `Name=orders-service`:

```sh
/tmp/galaxio-tutorial/galaxio template init examples/service \
  --registry local:examples/templates/registry \
  --set Name=orders-service \
  -d /tmp/galaxio-tutorial/orders-service
```

The command prints the rendered file count:

```text
Rendered examples/service to /tmp/galaxio-tutorial/orders-service (3 files)
```

For manifest rules, see [Templates, configuration, and codegen reference](../reference/templates-and-configuration.md).

## 3. Generate Gatling scripts from an API specification

Generate Gatling Scala actions, scenarios, and JSON body templates from the bundled Petstore Swagger specification into `/tmp/galaxio-tutorial/petstore-load`:

```sh
/tmp/galaxio-tutorial/galaxio generate swagger \
  --from internal/codegen/testdata/petstore-swagger2.yaml \
  --dest /tmp/galaxio-tutorial/petstore-load \
  --package org.example.perf
```

The command prints counts for each generated file type and any file conflicts:

```text
Generated 4 action files, 3 scenario files, 1 body files in /tmp/galaxio-tutorial/petstore-load
Files written: 8, skipped: 0, conflicts: 0, overwritten: 0
```

List the generated files to inspect the directory layout:

```sh
ls /tmp/galaxio-tutorial/petstore-load/cases /tmp/galaxio-tutorial/petstore-load/scenarios
```

Each API tag group gets an `*Actions.scala` file and a `*Scenario.scala` file, alongside `AuthActions.scala` for the specification's security definitions:

```text
/tmp/galaxio-tutorial/petstore-load/cases:
AuthActions.scala
OrdersActions.scala
PetsActions.scala
StatusActions.scala

/tmp/galaxio-tutorial/petstore-load/scenarios:
OrdersScenario.scala
PetsScenario.scala
StatusScenario.scala
```

## 4. Summarize and export a finished Gatling run

Copy a recorded Gatling 3.13.1 `simulation.log` from the test corpus into the temporary directory so exported files stay outside the repository:

```sh
cp internal/report/testdata/corpus/gatling/3.13.1/simulation.log /tmp/galaxio-tutorial/simulation.log
```

Run `galaxio report gatling` on the copied log:

```sh
/tmp/galaxio-tutorial/galaxio report gatling /tmp/galaxio-tutorial/simulation.log
```

`galaxio` reads the binary log once and prints the run summary, response-time table, and response-time bands:

```text
run         io.galaxio.parsec.corpus.CorpusSimulation
id          io.galaxio.parsec.corpus.CorpusSimulation
started     2026-09-06T04:47:41.110Z
tool        gatling 3.13.1
log         binary, /tmp/galaxio-tutorial/simulation.log
found by    path
span        2026-09-06T04:47:41.603Z .. 2026-09-06T04:47:44.829Z (3.226s)
requests    102 (84 ok, 18 failed)
groups      12 traversals
users       12 events
errors      6
assertions  10 payloads the run declared

102 requests · 25.5 req/s      ✓ 84 ok · 82.35 % · 21/s      ✗ 18 failed · 17.65 % · 4.5/s

response time, ms       min   mean    std    p50    p75    p95    p99    max
all                       0     89    353      1      1   1427   1502   1503
✓ ok                      0    108    387      1      1   1502   1502   1503
✗ failed                  0      1      1      1      2      4      4      4

███████████████░░░░░  76.47 %    78  ok under 800 ms
░░░░░░░░░░░░░░░░░░░░      0 %     0  ok 800 to 1200 ms
█░░░░░░░░░░░░░░░░░░░   5.88 %     6  ok 1200 ms and over
████░░░░░░░░░░░░░░░░  17.65 %    18  failed

times in ms · percentiles are galaxio's t-digest estimates, interpolated
```

The closing line notes that percentiles are interpolated t-digest estimates. See [About reporting, percentiles, and Gatling compatibility](../explanation/reporting-and-percentiles.md) to learn how the estimates relate to Gatling 3.11 and 3.13+.

Export the legacy `global_stats.json` file next to the log:

```sh
/tmp/galaxio-tutorial/galaxio report gatling /tmp/galaxio-tutorial/simulation.log -o global_stats
ls /tmp/galaxio-tutorial/js
```

When export succeeds, the command prints nothing to `stdout` and writes `global_stats.json` under `/tmp/galaxio-tutorial/js/`:

```text
global_stats.json
```

Remove the temporary directory when you finish:

```sh
rm -rf /tmp/galaxio-tutorial
```

## Next steps

- Install `galaxio` permanently or run it in CI with [How to install and update galaxio](../how-to/install-and-update.md).
- Explore all CLI commands and flags in the [CLI reference](../reference/cli.md).
