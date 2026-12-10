# Reference

This section provides the exact, authoritative technical specification of `galaxio`: commands, flags, environment variables, exit codes, manifest schemas, and report output formats, verified directly against the source code.

## Command surface and configuration

Look up command syntax, flag types, defaults, JSON output schemas, configuration files, and template/codegen contracts.

- [CLI Reference](cli.md) — Complete specification of `galaxio` commands, global flags, environment variables, and exit codes.
- [Templates, Configuration, and Codegen Reference](templates-and-configuration.md) — Configuration file (`~/.galaxio/config.yaml`), cache layout, source schemes, YAML manifest schemas, and generated Scala/sbt directory layouts.

## Load-test reporting

Look up supported Gatling log formats, run discovery rules, summary metrics, and legacy JSON export schemas.

- [Report Output Reference](report-output.md) — Supported Gatling versions, run description and summary fields, `-o stats,global_stats` schemas, terminal colour/progress rules, and `galaxio report` exit codes.
