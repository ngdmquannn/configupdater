# ConfigUpdater

[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE) ![Status: alpha](https://img.shields.io/badge/status-alpha-orange)

ConfigUpdater lets application teams change their own runtime configuration (flags, arguments, environment variables) through GitOps, and it won't deploy a flag that the image doesn't declare.

> [!NOTE]
> In v0.1.0, you run `configupdater lint` and `configupdater render` from a CI job, as [Render in CI](docs/ci.md) shows. The controller this page describes is still in development, and [the status page](docs/status.md) tracks it.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/overview-dark.svg">
    <img alt="app-config.yaml and the image are pushed to an OCI registry; ConfigUpdater checks them and commits to the GitOps repository, which Argo CD or Flux syncs" src="docs/assets/overview-light.svg">
  </picture>
</p>

## The problem

Your service has a flag, `--checkout-v2`, that only the team who wrote it understands. It lives in a manifest in the platform team's GitOps repository. Turning it on in staging means opening a ticket and waiting for someone without context to approve a one-line change.

The flag can also arrive too early. Say the manifest change merges before the image that defines the flag. A Go service using the standard `flag` package then exits with `flag provided but not defined: -checkout-v2`, and the pods crash-loop until someone reverts it. [The problem](docs/problem.md) has the longer version.

## How it works

ConfigUpdater works like [argocd-image-updater](https://github.com/argoproj-labs/argocd-image-updater), but for configuration instead of image tags:

1. You keep the values in `app-config.yaml` in your application repository. When it changes, CI pushes it to your registry as an OCI artifact.
2. When CI builds an image, it attaches a flag schema: the list of flags and environment variables that binary accepts.
3. The controller checks the newest configuration against the platform team's policy and against the schema of the image your GitOps repository deploys.
4. If both checks pass, it commits the change to the GitOps repository, or opens a merge request for protected branches. Argo CD or Flux applies it like any other commit.

If that image doesn't declare a flag yet, nothing is written. The controller reports `SchemaMismatch` and tries again once the image updater deploys a newer image.

## Example

You add a flag in the same commit as the code that reads it:

```yaml
# app-config.yaml
apiVersion: configupdater.ngdmquannn.github.io/v1alpha1
kind: AppConfig
workloads:
  api:
    flags:
      checkout-v2: "true"   # new
      cart-ttl: 30m
```

Once the deployed `shop-api` image declares `checkout-v2`, ConfigUpdater writes a Kustomize Component to the GitOps repository, and the `api` container starts with:

```yaml
args:
  - --database-url=$(DATABASE_URL)   # set by the platform team
  - -cart-ttl=30m                    # from app-config.yaml
  - -checkout-v2=true                # from app-config.yaml
```

The platform team decides the rest in a `ConfigUpdater` resource:

- which directories and containers receive the values
- which flag and variable names you're allowed to set
- how flags are spelled: `--name=value` by default, or `-name=value`, `--var NAME=value`, `-Dname=value` or environment variables
- whether changes land as commits or as merge requests

You can't override anything the base manifest already sets, and secrets stay in your secret store. See [`examples/`](examples/) for complete files, including a GitOps fixture you can build with `kubectl kustomize`.

## Requirements

You need:

- Argo CD or Flux, deploying Kustomize overlays
- An OCI registry that supports the referrers API (OCI 1.1), such as Harbor 2.8 or later
- GitLab, if you want changes as merge requests; direct commits work with any Git host

## Compared with other tools

| Tool | What it updates | Checks names against the deployed image |
|---|---|---|
| ConfigUpdater | Flags, arguments and env in Git | Yes |
| [argocd-image-updater](https://github.com/argoproj-labs/argocd-image-updater) | Image tags in Git | No |
| [Reloader](https://github.com/stakater/Reloader) | Restarts pods when a ConfigMap or Secret changes | No |
| [Kargo](https://github.com/akuity/kargo) | Promotes images, charts and Git commits between stages | No |

ConfigUpdater doesn't update images, so keep using your image updater alongside it. The first version writes Kustomize only; Helm values support is planned.

## Status

From v0.2.0 the CLI has three commands: [`configupdater lint`](docs/lint.md) checks `app-config.yaml` in CI, [`configupdater render`](docs/render.md) writes the Component the controller would commit, and [`configupdater render-alerts`](docs/alerts.md) renders developers' alert rules into a PrometheusRule per environment. Download a release archive, use the `ghcr.io/ngdmquannn/configupdater` container image or build from source, as [Install](docs/lint.md#install) shows. CI jobs run the commands and publish the result as an OCI artifact or a merge request. The controller comes next, then merge requests from the controller and the Helm chart.

## Learn more

The docs go deeper on each part:

- [The problem](docs/problem.md): where application-owned flags end up today, and what goes wrong
- [Concepts](docs/concepts.md): AppConfig, ConfigUpdater, flag schema and guardrails
- [FAQ](docs/faq.md): secrets, rollbacks, Helm and registries
- [Render in CI](docs/ci.md): run lint and render from a CI job and publish to Argo CD, before the controller exists
- [Alert rules](docs/alerts.md): from v0.2.0, render developers' Prometheus rules into one PrometheusRule per environment
- [Proposal](docs/proposals/0001-configupdater.md): the full API, reconciliation and security model
