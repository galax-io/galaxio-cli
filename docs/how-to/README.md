# How-to guides

The how-to guides cover common tasks for using `galaxio` in local development and CI pipelines. They assume basic familiarity with Gatling and command-line tools. For full flag definitions and schemas, see the [Reference](../reference/README.md).

## Setup and updates

Keep `galaxio` installed, configured on your `PATH`, and updated across workstations and containers.

- [How to install and update galaxio](install-and-update.md)

## Authoring load tests

Scaffold Gatling projects from template registries and generate Scala test sources from existing API specifications or browser traffic.

- [How to scaffold a load-test project from a template](scaffold-and-manage-templates.md)
- [How to generate Gatling scripts from an API specification or recording](generate-gatling-scripts.md)

## Reporting in CI

Read finished Gatling logs, set percentile and response-time limits, and export legacy JSON statistics for CI dashboards.

- [How to summarize and export Gatling test results in CI](report-gatling-runs.md)
