# How to summarize and export Gatling test results in CI

Read finished Gatling `simulation.log` files (text and binary formats) in one pass, check response-time bands and percentiles, and export legacy `stats.json` and `global_stats.json` files for downstream reporting tools.

For exact output schemas, supported Gatling versions, and exit codes, see the [Report output reference](../reference/report-output.md). For percentile estimator behavior, see [About reporting, percentiles, and Gatling compatibility](../explanation/reporting-and-percentiles.md).

## Summarize a completed run

Run `galaxio report gatling` from the root of a Maven or sbt Gatling project to inspect the latest run under `target/gatling`:

```sh
galaxio report gatling
```

If your project uses Gradle or stores results elsewhere, pass the results directory, a run directory, or a `simulation.log` path:

```sh
galaxio report gatling build/reports/gatling
galaxio report gatling target/gatling/mysim-20260906044741110
galaxio report gatling path/to/simulation.log
```

## Customize percentiles and SLA response-time bands

To track different percentiles or response-time limits than Gatling's defaults (`50,75,95,99` and `800,1200`), override them with `--percentiles` and `--bounds`:

```sh
galaxio report gatling --percentiles 90,99.9 --bounds 500,1500
```

## Export `stats.json` and `global_stats.json` for legacy integrations

If a CI plugin (such as a Gatling dashboard publisher) requires Gatling's legacy `js/stats.json` or `js/global_stats.json` files that newer Gatling releases no longer write, export them with `-o`:

```sh
galaxio report gatling target/gatling/mysim-20260906044741110 -o global_stats
galaxio report gatling target/gatling/mysim-20260906044741110 -o stats,global_stats
```

When exporting, you must pass exactly four distinct percentile ranks (for example `--percentiles 50,90,95,99`).

If either file already exists under `<run>/js/`, add `--overwrite` to replace it:

```sh
galaxio report gatling target/gatling/mysim-20260906044741110 -o stats,global_stats --overwrite
```

## Run reliably in CI pipelines

- Suppress human output while keeping errors and warnings: pass `--quiet` when you only want the exit status and warnings about unverified Gatling versions or untimed requests.
- Disable ANSI escape sequences: pass `--no-color` or set `NO_COLOR=1` if your log collector does not strip terminal escapes when attached to a pseudo-TTY.
- Handle exit codes: treat exit `1` as a run or log failure (including truncated logs, zero-span runs with requests, or lost outcomes) and exit `2` as invalid CLI arguments or flags.
