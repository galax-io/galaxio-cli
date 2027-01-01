# How to generate Gatling scripts from an API specification or recording

Generate Scala/sbt Gatling actions, scenarios, files of values, and request body templates from a Swagger 2.0 or OpenAPI 3 spec, a browser HAR recording, or a Postman Collection v2.1 export.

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

If you do not already have a Gatling project repository, pass `--init` to render the `gatling/scala-sbt` project skeleton and place the generated `cases/`, `feeders/`, `scenarios/`, and `resources/` files into `src/test/scala/...` and `src/test/resources/` in a single step:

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

The simulations of the project run the generated scenario: the one of the group, or `AllScenario` when there are several groups. If `galaxio` warns that the template `has no inputs ScenarioObject, DebugRequests, HttpExampleEnabled`, the template is older than these inputs, and its simulations still send only their own example. Take a newer template, or put the scenario the warning names into `Debug`, `Stability`, and `MaxPerformance` by hand.

## Fill in the values

Every variable of a request, written `#{name}`, takes its value from the file of its group, `feeders/<Group>Feeder.scala`. The comment above a value names the requests that use it and tells where it comes from:

```scala
// GET /orders, query "status": example from the specification
"status" -> "new",

// POST /orders, body "quantity": made up from the type integer
"quantity" -> 1,

// TODO GET /orders/{orderId}, path "orderId": the specification has no value
// "orderId" -> "",
```

1. Find what `galaxio` does not know:
   ```sh
   grep -rn -A 5 TODO --include='*Feeder.scala' ./perf-tests/src/test/scala
   ```
2. Write each value and remove the `//` before it. For the file of an upload, write its path; for a field without a type that is an object, write a `Map`.
3. Replace the values that are `made up from the type`: they have the right type, and your service may still refuse them.

Do not commit a secret with the project. Read it from the environment instead, with `getStringParam` of [gatling-picatinny](https://github.com/galax-io/gatling-picatinny), which a project of `--init` has:

```scala
import org.galaxio.gatling.config.SimulationConfig.getStringParam

"password" -> getStringParam("password"),
```

Add the line `password = ${?PASSWORD}` to `simulation.conf`.

For the order in which `galaxio` looks for a value, and for the names it takes for secrets, see [Files of values](../reference/templates-and-configuration.md#files-of-values).

## Give the authorization

A project from a HAR recording or a Postman collection sends the authorization of its source, but none of its values. `cases/AuthActions.scala` reads each of them with `getStringParam` of gatling-picatinny, and every scenario starts with `AuthActions.authorize`, once per virtual user.

With `--init` the settings are in `src/test/resources/simulation.conf`, each read from an environment variable:

```hocon
token = ${?TOKEN}
basicUsername = ${?BASIC_USERNAME}
basicPassword = ${?BASIC_PASSWORD}
picatinny.redaction.additionalSensitiveKeys = ${?picatinny.redaction.additionalSensitiveKeys} ["token", "basicUsername", "basicPassword"]
```

The last line keeps the values out of the log of a run: on its own, picatinny masks only the names it knows.

Set the variables of your project and run:

```sh
TOKEN=... BASIC_USERNAME=... BASIC_PASSWORD=... sbt "Gatling/testOnly *Debug"
```

Without a value the run stops before its first request and names the setting: `Missing required simulation config value: token`.

Without `--init`, add gatling-picatinny to your project and the lines of the warning to your `simulation.conf`.

A JWT of a Postman collection is signed for every virtual user with the algorithm of the collection. Give its secret, or the path of the file of its private key.

Of the claims of the collection only `iss`, `sub`, `aud`, `exp`, `nbf`, `iat` and `jti` are written into the code. Give every other claim a value before the run, or the run stops and names the setting:

```sh
JWT_SECRET=... JWT_CLAIM_DEPARTMENT=qa JWT_CLAIM_PIN=4921 sbt "Gatling/testOnly *Debug"
```

To get a token yourself, for example with a login request, write the request into `AuthActions` and run it in `authorize`, so that it saves the attribute the requests send:

```scala
private val login = http("login")
  .post("/oauth/token")
  .formParam("grant_type", "client_credentials")
  .check(jsonPath("$.access_token").saveAs("token"))

val authorize = exec(login)
```

Remove the `getStringParam` line of a value you no longer give, and import `io.gatling.http.Predef._`.

Chrome leaves `Authorization` and cookies out of a HAR by default. To record them, turn on **Allow to generate HAR with sensitive data** under **Preferences > Network** in the DevTools settings, and export the HAR with sensitive data. Such a file holds your secrets: do not commit it.

## Check the requests with `Debug`

```sh
cd ./perf-tests
sbt "Gatling/testOnly *Debug"
```

`Debug` sends every generated request once. It passes when none failed and the number of successful requests is at least the number of generated ones. Right after generation it usually fails, because a value is still missing:

| What you see | What to do |
| --- | --- |
| `No attribute named 'orderId' is defined` | The request was not sent. Fill in `orderId` in the file of values. |
| `status.find.is(200), but actually found 404` | The service refused the request, often because of a made-up value. Replace the value. |
| Fewer successful requests than expected, and neither of the two above | `Debug` ran out of time: it stops after `testDuration`, 5 seconds in the template. Add `-DtestDuration="1 minute"` to the `sbt` command, or change it in `simulation.conf`. |

Two things can hide a request that was not sent, because they add successful requests to the count: an enabled plugin, such as Kafka, and a redirect the description does not mention. The log names the missing variable all the same.

## Look at what was left out

`galaxio` prints a `warning:` with the request for every part it does not generate, such as a GraphQL body or an object inside a form. Add these parts by hand. The whole list is in [What is not generated](../reference/templates-and-configuration.md#what-is-not-generated).

After a HAR recording or a Postman collection, look through the generated files before you commit them. A secret in a header, a cookie, a query, a form, or a JSON body becomes a `TODO`, but `galaxio` does not recognise one in a path, in a body that is not JSON, in a Postman script, which is copied as a comment, or under a name that says nothing.

## Handle re-generation into an existing directory

When you run the same command again, files that already match are skipped. The strategy applies to files whose content differs.

When `--dest` already contains generated files, pick the `--if-exists` strategy that matches your workflow:

- **Keep handwritten changes safe for manual review** (default `suffix` writes `*.scala.generated` / `*.generated.json` alongside existing files; `sbt` does not compile the copies, so the project still builds):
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

You change the files of values in every project, so `suffix` is the strategy to generate with again. List the copies, compare each with your file, take over what is new, and delete the copy:

```sh
find . -name '*.generated*' -not -path './target/*'
diff src/test/scala/org/example/perf/perftests/feeders/PetsFeeder.scala{,.generated}
```
