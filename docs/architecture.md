# How the code fits together

This page maps the ConfigUpdater code: the `configupdater` command, the packages under `internal/` and `api/`, what goes in and what comes out. Read it before you add a package, a flow or an external system, and update the diagram in the same change. The [proposal](proposals/0001-configupdater.md) says what the code must do; this page says where each part of it lives.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/architecture-dark.svg">
    <img alt="app-config.yaml, a ConfigUpdater, a flag schema and a GitOps checkout go into the lint and render commands; packages parse, check, build and write the app-config Component into each target directory; a separate lane shows the CI, Security, Scorecard and Release workflows" src="assets/architecture-light.svg">
  </picture>
</p>

## Packages

Each package does one job:

- **`cmd/configupdater`**: the command line; `lint` and `render` read files, call the packages below and print problems; `version` prints the version, commit and date of the build
- **`api/v1alpha1`**: the ConfigUpdater resource types, their defaults and their validation
- **`internal/appconfig`**: parses `app-config.yaml` and merges an environment's overrides onto the workload defaults
- **`internal/flagschema`**: parses a flag schema JSON, the one CI attaches to an image, and reports names it doesn't declare
- **`internal/validate`**: the validation rules that need only an AppConfig, such as reserved env names and credentials
- **`internal/policy`**: checks flag, env and passthrough names against the allow and deny globs in the ConfigUpdater
- **`internal/names`**: checks Kubernetes object names, which end up in file paths, patches and logs
- **`internal/render`**: turns one workload's merged configuration into container args or env entries
- **`internal/manifest`**: finds target directories in a GitOps checkout, builds them with Kustomize and finds containers
- **`internal/component`**: writes the `app-config/` Kustomize Component, one JSON 6902 patch per workload

## How a render flows

`configupdater render --config cu.yaml --gitops ./gitops app-config.yaml` runs these steps:

1. `api/v1alpha1` loads and validates the ConfigUpdater. `internal/appconfig` parses `app-config.yaml`.
2. `internal/validate` applies the AppConfig rules. `internal/appconfig` merges the overrides for `spec.environment`.
3. For each target, `internal/manifest` finds the matching directories and builds each one with Kustomize.
4. For each selected workload, `internal/manifest` finds its containers in the built output.
5. `internal/render` turns the merged configuration into args or env. `internal/policy` checks every name.
6. `internal/manifest` reports names the base manifest already sets, so nothing in the base can be overridden.
7. If nothing failed, the command builds each directory again with the rendered Component and checks the args and env arrived.
8. `internal/component` writes `<target>/app-config/`, or with `--check` only reports which directories are out of date. Without `--source` and `--digest`, `--check` first reads the existing headers and compares against the first usable one.

Any problem stops the command before step 8, so it writes nothing. `configupdater lint` runs only the AppConfig parts of steps 1 and 2. With `--schema` and `--container`, it also runs `internal/flagschema` on each environment.

## Where the controller plugs in

The controller doesn't exist yet. It will run the same steps on a timer instead of from files on your laptop:

- A registry client fetches the AppConfig artifact with the highest `seq` and the flag schema of each deployed image. It replaces the file reads in step 1 and adds an `internal/flagschema` check to step 5.
- A Git client clones the GitOps repository into a checkout for steps 3 to 7. After step 8 it commits the change if the tree changed, or updates a merge request when `writeBack.mode` is `PullRequest` or the branch is protected.
- A reconciler calls the steps above and records the result in the ConfigUpdater status.

The packages under `internal/` stay shared, so `render` shows what the controller would commit, except that it skips the schema check. The [Reconciliation](proposals/0001-configupdater.md#reconciliation) section of the proposal has the full loop.

## CI

The lane at the bottom of the diagram shows the GitHub Actions workflows:

- **CI**: runs the tests, golangci-lint, `hack/verify.sh` checks and a goreleaser snapshot of the release on pull requests and on pushes to `develop`, `main` and `release`; checks commit messages on pull requests
- **Security**: CodeQL, govulncheck and a full-history gitleaks scan on the same events and weekly; dependency review on pull requests
- **Scorecard**: the OpenSSF supply-chain rating, on `develop` and weekly
- **Release**: on a `vX.Y.Z` tag, builds the archives with goreleaser, writes an SBOM for each and signs the checksums with cosign. It also pushes the multi-arch CLI image to GHCR, `ghcr.io/ngdmquannn/configupdater`, with an SBOM attestation and a cosign signature on its digest

## Decisions

[docs/decisions/](decisions/README.md) lists every change to the proposal since it was written.
