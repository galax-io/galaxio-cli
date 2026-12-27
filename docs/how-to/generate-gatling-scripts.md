# How to generate Gatling scripts from an API specification or recording

Generate Scala/sbt Gatling actions, scenarios, and request body templates from a Swagger/OpenAPI spec, a browser HAR recording, or a Postman Collection v2.1 export.

For output layouts and all flag details, see the [CLI Reference](../reference/cli.md) and [Templates, Configuration, and Codegen Reference](../reference/templates-and-configuration.md).

## Generate into a standalone directory

Choose the subcommand matching your source artifact:

- **From Swagger 2.0 or OpenAPI 3.x (YAML or JSON)**:
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --package org.example.perf
  ```
- **From a browser-exported HAR 1.2 recording**:
  ```sh
  galaxio generate har --from ./recording.har --dest ./out
  ```
  If your load test must replay static assets (images, CSS, JS, fonts) alongside API requests, add `--include-static`:
  ```sh
  galaxio generate har --from ./recording.har --dest ./out --include-static
  ```
- **From a Postman Collection v2.1 export**:
  ```sh
  galaxio generate postman --from ./collection.json --dest ./out
  ```

If you are running code generation from an automated script and need counts of generated and conflicted files, add `-o json`.

## Scaffold a full Gatling project and overlay generated files

If you do not already have a Gatling project repository, pass `--init` to render the `gatling/scala-sbt` project skeleton and place the generated `cases/`, `scenarios/`, and `resources/` files into `src/test/scala/...` and `src/test/resources/` in a single step:

```sh
galaxio generate swagger --from ./petstore.yaml --init --dest ./perf-tests --package org.example.perf
```

If you need custom template inputs (for example enabling optional plugins or overriding `NameWord`), pass `--values` or `--set`:

```sh
galaxio generate swagger \
  --from ./petstore.yaml \
  --init \
  --dest ./perf-tests \
  --package org.example.perf \
  --set KafkaPluginEnabled=true
```

If you use a custom or local template registry, pass `--registry` alongside `--init`.

## Handle re-generation into an existing directory

When you run the same command again, files that already match are skipped. The strategy applies to files whose content differs.

When `--dest` already contains generated files, pick the `--if-exists` strategy that matches your workflow:

- **Keep handwritten changes safe for manual review** (default `suffix` writes `*.generated.scala` / `*.generated.json` alongside existing files):
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --if-exists suffix
  ```
- **Review diffs inline with conflict markers**:
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --if-exists merge
  ```
- **Leave existing files untouched** (warnings go to `stderr`):
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --if-exists skip
  ```
- **Replace changed files cleanly** (identical files are skipped):
  ```sh
  galaxio generate swagger --from ./petstore.yaml --dest ./out --if-exists overwrite
  ```

If you re-run with `--init` against a non-empty destination directory, you must pass `--if-exists` explicitly on the command line.
