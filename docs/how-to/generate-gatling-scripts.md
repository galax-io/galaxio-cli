# How to generate Gatling scripts from an API specification or recording

Generate Scala/sbt Gatling actions, scenarios, and request body templates from a Swagger/OpenAPI spec, a browser HAR recording, or a Postman Collection v2.1 export.

For output layouts and all flag details, see the [CLI reference](../reference/cli.md) and [Templates, configuration, and codegen reference](../reference/templates-and-configuration.md).

## Generate into a standalone directory

Choose the subcommand matching your input file:

- From Swagger 2.0 or OpenAPI 3.x (YAML or JSON):
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --package org.example.perf
  ```
- From a HAR 1.2 recording exported from a browser:
  ```sh
  galaxio generate har --from ./recording.har --dest ./out
  ```
  If your load test needs to replay static assets (images, CSS, JS, fonts) alongside API requests, add `--include-static`:
  ```sh
  galaxio generate har --from ./recording.har --dest ./out --include-static
  ```
- From a Postman Collection v2.1 export:
  ```sh
  galaxio generate postman --from ./collection.json --dest ./out
  ```

If you run code generation from an automated script and need counts of generated and conflicted files, add `-o json`.

## Scaffold a full Gatling project and overlay generated files

If you do not have a Gatling project repository yet, pass `--init` to create the `gatling/scala-sbt` project skeleton and place the generated `cases/`, `scenarios/`, and `resources/` files into `src/test/scala/...` and `src/test/resources/` in one step:

```sh
galaxio generate swagger --from ./petstore.yaml --init --dest ./perf-tests --package org.example.perf
```

To pass custom template inputs (such as enabling optional plugins or overriding `NameWord`), use `--values` or `--set`:

```sh
galaxio generate swagger \
  --from ./petstore.yaml \
  --init \
  --dest ./perf-tests \
  --package org.example.perf \
  --set KafkaPluginEnabled=true
```

If you use a custom or local template registry, pass `--registry` alongside `--init`.

## Handle regeneration into an existing directory

When `--dest` already contains generated files, choose an `--if-exists` option:

- Keep handwritten changes for manual review (the default `suffix` writes `*.generated.scala` and `*.generated.json` alongside existing files):
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --if-exists suffix
  ```
- Review diffs inline with conflict markers:
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --if-exists merge
  ```
- Leave existing files untouched (warnings go to `stderr`):
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --if-exists skip
  ```
- Replace changed files (identical files are skipped):
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --if-exists overwrite
  ```

If you run `--init` against a non-empty destination directory, you must pass `--if-exists` on the command line.
