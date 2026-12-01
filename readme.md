# `panascais-docker/toolkit`

[![GitHub Workflow Status](https://img.shields.io/github/actions/workflow/status/panascais-docker/toolkit/main.yml?branch=master&style=flat-square)](https://github.com/panascais-docker/toolkit/actions?query=workflow%3Amain)
[![License](https://img.shields.io/github/license/panascais-docker/toolkit.svg?style=flat-square)](license)

The build and publish helpers shared by the `panascais-docker` image repositories ([node](https://github.com/panascais-docker/node), [ci-node](https://github.com/panascais-docker/ci-node), [ci-go](https://github.com/panascais-docker/ci-go), [ci-rust](https://github.com/panascais-docker/ci-rust), [mongodb](https://github.com/panascais-docker/mongodb) and [nats](https://github.com/panascais-docker/nats)), as the Go module `github.com/panascais-docker/toolkit` and the `setup-builder` action. Each repository keeps its own versions, variants, tags and smoke tests.

## Usage

```go
registries := []toolkit.Registry{
	{Host: "ghcr.io", Image: "ghcr.io/panascais-docker/node/node", Secrets: "CONTAINER", Parallelism: 4},
	{Image: "panascais/node", Secrets: "DOCKER", Parallelism: 1},
	{Host: "quay.io", Image: "quay.io/panascais/node", Secrets: "QUAY", Parallelism: 4},
}

digest, err := toolkit.Push(ctx, toolkit.PushOptions{Registries: registries, Platform: "linux/amd64", Arguments: arguments, Source: source})
err = toolkit.Publish(ctx, registries[0], fingerprintAnnotation, publications, force)
err = toolkit.Mirror(ctx, registries[0], registries[1:], publications)
```

A repository that builds several targets per job with `buildx bake` passes `PushOutput(registries[0])` as each target's output and reads the pushed digests with `ReadBakeDigests` from bake's `--metadata-file`.

`Registry.Login` reads `<Secrets>_REGISTRY_USERNAME` and `<Secrets>_REGISTRY_TOKEN`. `Push` signs in on its own, and the publish job signs in to GHCR first for `buildx imagetools`. `PublishedFingerprint`, `Publish` and `Mirror` pass the same variables to their registry requests in memory through `CraneOptions`, which callers can pass to `crane` too, and fall back to the docker configuration for a registry without them, so the plan and mirror jobs need no `docker login`.

```yaml
- name: setup docker builder
  uses: panascais-docker/toolkit/setup-builder@v0
```

`setup-builder` sets up buildx with BuildKit pulled through `mirror.gcr.io`, which also mirrors Docker Hub for the builds, and falls back to Docker Hub when the mirror has not cached BuildKit yet.

## Publish

1. **plan** compares the fingerprint of every target with the `PublishedFingerprint` annotation on GHCR and lists the stale ones.
2. **build** runs the whole matrix at once. `Push` signs in to every registry, so base image pulls are authenticated, but pushes to GHCR only, by digest. `WriteDigest` stores the digest for the publish job.
3. **publish** reads them with `ReadDigests` and `Publish` creates the multi-platform indexes on GHCR, annotated with the fingerprint. An index whose fingerprint and tags are current is skipped unless forced. Downstream images start right after it.
4. **mirror** copies every tag to Docker Hub and Quay with `Mirror`. It reads only from GHCR and copies by digest, so the digests are identical on every registry. A tag whose digest already matches is skipped with a HEAD request, which does not count against the Docker Hub pull quota.

`Retry` and `RetryError` retry transient registry errors (429 bursts, 5xx responses, timeouts, connection resets and unexpected EOFs) five times, 30 seconds apart and doubling, plus jitter. They fail at once on the Docker Hub pull rate limit, which only refills over 6 hours.

## Release

A release is tagged `v<major>.<minor>.<patch>` and moves the floating `v<major>` tag the repositories use for `setup-builder`. A repository picks up a release by bumping the module in its `go.mod` together with the action tag in its workflows.

## Contributors

- Silas Rech [(silas@panascais.net)](mailto:silas@panascais.net)
- Maximilian Schagginger [(max@panascais.net)](mailto:max@panascais.net)

## Contributing

Interested in contributing to **Toolkit**? Contributions are welcome, and are accepted via pull requests. Please [review these guidelines](contributing.md) before submitting any pull requests.

## License

Code licensed under [MIT](license), documentation under [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/).
