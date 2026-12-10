# How to scaffold a load-test project from a template

Use `galaxio template` to list templates, scaffold a Gatling project with custom inputs, use a private or local registry, and validate custom template packs.

For manifest schemas and flag definitions, see the [Templates, configuration, and codegen reference](../reference/templates-and-configuration.md) and [CLI reference](../reference/cli.md).

## Discover and render a template

1. List templates in the active registry to find the `<pack>/<template>` identifier:

   ```sh
   galaxio template list
   ```

2. Render the template into a target directory:

   ```sh
   galaxio template init gatling/scala-sbt -d ./perf-tests
   ```

To customize project metadata or optional protocol plugins (such as Kafka, JDBC, or AMQP in Gatling packs), pass `--set Key=Value` flags or a YAML values file:

```sh
galaxio template init gatling/scala-sbt \
  --set Name=orders-api \
  --set Package=org.example.perf \
  --set PackagePath=org/example/perf \
  --set KafkaPluginEnabled=true \
  -d ./perf-tests
```

To share team defaults across projects, put them in a YAML file and override individual keys with `--set`:

```sh
galaxio template init gatling/scala-sbt --values ./values.yaml --set Name=orders-api -d ./perf-tests
```

## Use a private or local registry

To override the registry for one command without changing your saved configuration, pass `--registry`:

```sh
galaxio template list --registry local:examples/templates/registry
galaxio template init examples/service --registry local:examples/templates/registry -d ./tmp/example-service
```

To use an internal registry across commands, save it in `~/.galaxio/config.yaml` (or the file set in `GALAXIO_CONFIG`):

```sh
galaxio template configure --registry github:my-org/my-registry
galaxio template configure --show
```

Check that your configured registry and all declared packs are reachable and valid:

```sh
galaxio doctor
```

## Force a fresh download of cached templates

`galaxio` caches remote GitHub templates locally. If a remote source changes or you want to remove cached files, clear the cache before running `template init`:

```sh
galaxio template clear-cache
```

## Create and validate a custom template pack

When creating a pack, follow the layout in [examples/templates](../../examples/templates/registry/galaxio-registry.yaml):

1. Define `galaxio-pack.yaml` at the pack root and `galaxio-template.yaml` in each template subdirectory.
2. Validate the pack locally before publishing a GitHub release tag:

   ```sh
   galaxio template validate local:./my-pack
   ```

3. If you publish the pack on GitHub, create a release tag matching `v<pack.version>` and verify it remotely:

   ```sh
   galaxio template validate github:my-org/my-templates
   ```
