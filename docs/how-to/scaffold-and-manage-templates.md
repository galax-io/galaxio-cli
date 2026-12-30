# How to scaffold a load-test project from a template

Use `galaxio template` to discover templates, scaffold a Gatling project with custom inputs, point the CLI at a private or local registry, and validate your own template packs.

For manifest schemas and flag definitions, see the [Templates, Configuration, and Codegen Reference](../reference/templates-and-configuration.md) and [CLI Reference](../reference/cli.md).

## Discover and render a template

1. List templates in the active registry to find the `<pack>/<template>` identifier:

   ```sh
   galaxio template list
   ```

2. Render the template into a target directory:

   ```sh
   galaxio template init gatling/scala-sbt -d ./perf-tests
   ```

If you want to customize project metadata or optional protocol plugins (such as Kafka, JDBC, or AMQP in Gatling packs), pass `--set Key=Value` flags or a YAML values file:

```sh
galaxio template init gatling/scala-sbt \
  --set Name=orders-api \
  --set Package=org.example.perf \
  --set PackagePath=org/example/perf \
  --set KafkaPluginEnabled=true \
  -d ./perf-tests
```

If you maintain standard team defaults across projects, put them in a YAML file and override individual keys with `--set`:

```sh
galaxio template init gatling/scala-sbt --values ./values.yaml --set Name=orders-api -d ./perf-tests
```

## Render into a directory that already has files

If the directory has files that differ from the template, `template init` lists them and asks before it replaces them. Answer `n`, or press Enter, to keep every file as it is.

In a script or a CI job there is no one to ask, so the command writes nothing and exits `1`. If you want the template's version of those files, commit your changes and pass `--overwrite`:

```sh
galaxio template init gatling/scala-sbt -d ./perf-tests --overwrite
```

## Use a private or local registry

If you want to override the registry for a single command without modifying your saved configuration, pass `--registry`:

```sh
galaxio template list --registry local:examples/templates/registry
galaxio template init examples/service --registry local:examples/templates/registry -d ./tmp/example-service
```

If your team uses an internal registry permanently, persist it in `~/.galaxio/config.yaml` (or the file in `GALAXIO_CONFIG`):

```sh
galaxio template configure --registry github:my-org/my-registry
galaxio template configure --show
```

Verify that your configured registry and all declared packs are reachable and valid:

```sh
galaxio doctor
```

## Keep a pack in a subdirectory of a GitHub repository

A pack does not need a repository of its own: it can live in a directory next to code or to other packs. Write the directory after the repository, and a branch, tag or commit after `#`:

```sh
galaxio template validate 'github:galax-io/galaxio-cli/examples/templates/packs/basic#v0.26.0'
```

To render from it, list the same source in a registry, here `my-registry/galaxio-registry.yaml`:

```yaml
apiVersion: galaxio.io/v1
kind: TemplateRegistry
packs:
  - name: examples
    source: github:galax-io/galaxio-cli/examples/templates/packs/basic#v0.26.0
    description: A pack in a subdirectory of a repository
```

```sh
galaxio template init examples/service --registry local:my-registry -d ./tmp/example-service
```

Write `#<ref>` for such a pack. Without it `galaxio` reads the registry and pack manifests from `main`, but the template itself from the tag `v<packVersion>` of the repository, and in a repository that holds more than the pack this tag is usually missing: see [GitHub refs](../reference/templates-and-configuration.md#github-refs).

A `github:` source is read without a token, so the repository has to be public. For a private repository, clone it and use `local:`.

## Force a fresh download of cached templates

The files of a tag `v<packVersion>` are cached locally. A source with `#<ref>`, such as `github:my-org/my-templates#main`, is downloaded on every run and needs no clearing. If a tag was moved or the cache needs to be purged, clear it before running `template init`:

```sh
galaxio template clear-cache
```

## Create and validate a custom template pack

When authoring your own pack, start from the layout in [examples/templates](../../examples/templates/registry/galaxio-registry.yaml):

1. Define `galaxio-pack.yaml` at the pack root and `galaxio-template.yaml` in each template subdirectory.
2. Validate the pack locally before publishing a GitHub release tag:

   ```sh
   galaxio template validate local:./my-pack
   ```

3. If you publish the pack on GitHub, create a release tag matching `v<pack.version>` and verify it remotely:

   ```sh
   galaxio template validate github:my-org/my-templates
   ```

   This reads `main`. Add `#v<pack.version>` to check the tag itself.
