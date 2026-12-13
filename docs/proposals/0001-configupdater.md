---
title: ConfigUpdater
authors:
  - "@ngdmquannn"
status: provisional
creation-date: 2026-12-13
last-updated: 2026-12-13
api-version: configupdater.ngdmquannn.github.io/v1alpha1
---

# ConfigUpdater: application flags delivered as OCI artifacts, written back to Git

The key words MUST, MUST NOT, SHOULD, SHOULD NOT and MAY are to be interpreted
as described in [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119).

## Summary

Application developers own a set of runtime flags, arguments and environment
variables that belong to application logic rather than to infrastructure:
feature toggles, event switches, cheat or debug modes, timeouts. In a typical
GitOps setup these values live in the deployment repository, which the
platform team owns, so changing a single flag means a ticket. When the values
are baked into the image instead, changing one means a full image build.

ConfigUpdater moves these values back to the application repository. Developers
declare them in an `app-config.yaml` file. CI publishes the file as an OCI
artifact next to the image. A Kubernetes controller, modelled on
[argocd-image-updater](https://github.com/argoproj-labs/argocd-image-updater),
watches the artifact, validates it, and writes it back to the GitOps
repository as a Kustomize Component, either as a direct commit or as a pull
request. The GitOps engine (Argo CD, Flux) then rolls the change out as usual.

Before writing anything, the controller checks that every flag in the new
configuration is understood by the image that is currently deployed. It reads
this from a *flag schema* that CI attaches to the image as an OCI referrer.

## Motivation

- Flag changes are application changes, but they are reviewed and merged by
  people who do not own the application.
- Rebuilding an image to flip a flag is slow and wasteful, and it couples two
  release cadences that have no reason to be coupled.
- Some servers only read runtime variables from repeated arguments such as
  `--var NAME=value`. Even values stored in a secret manager then have to be
  listed one by one in the manifest as `--var NAME=$(NAME)`, and every new
  variable is another manifest change.
- Go programs that use the standard `flag` package exit with status 2 on an
  unknown flag. A configuration that gets ahead of the image does not degrade
  gracefully; it crash-loops.

### Goals

- Developers can add, change and remove application flags without a ticket,
  and without an image build when only values change.
- Configuration has its own version stream, independent of the image, with an
  automated compatibility check against the deployed image.
- Git stays the source of truth: every change is a commit, audit and rollback
  work as they already do, and the GitOps engine's self-heal never fights the
  controller.
- Protected environments receive changes as pull requests with a readable,
  controller-generated diff.
- Developers cannot touch infrastructure (images, resources, addresses,
  credentials) through this channel, and cannot read secrets they could not
  read before.

### Non-Goals

- **Image updates.** Use argocd-image-updater, Flux image automation or your
  CI. ConfigUpdater reads the deployed image; it never changes it.
- **Configuration files and game data** (large JSON or tuning bundles). These
  are better served by mounting OCI artifacts as
  [image volumes](https://kubernetes.io/docs/tasks/configure-pod-container/image-volumes/)
  and may be covered by a later proposal.
- **Hot reload.** A flag change is a pod template change and therefore a
  rolling restart.
- **Secret values.** Secrets stay in the existing secret store. ConfigUpdater
  can reference a secret by name (see `passthrough`) but never handles a value.
- Webhooks, a UI, multi-cluster fan-out. Signature verification and GitHub pull
  requests are planned for later releases (see
  [Graduation Criteria](#graduation-criteria)).

## Proposal

### User Stories

#### Story 1: Flip an existing flag in a development environment

A developer changes `ARENA_LOADTEST: "off"` to `"on"` and commits only
`app-config.yaml`. CI skips the image build and pushes
`app-config:dev-1043-e5f6a7b8`. Within one reconcile interval the controller
renders the change into every `shard-*/app-config/` directory and commits it.
Argo CD syncs and the shards restart with the new value.

#### Story 2: Introduce a new flag together with the code that reads it

A commit adds the `-checkout-v2` flag to a Go service and sets it in
`app-config.yaml`. CI builds the image, attaches a flag schema that contains
`checkout-v2`, and pushes the configuration. The controller sees that the
deployed image does not know `checkout-v2` yet, reports
`Ready=False, reason=SchemaMismatch`, and writes nothing. Once the image
updater deploys the new image, the next reconcile passes the check and the
configuration is committed. The old image never receives the new flag.

#### Story 3: Enable a flag in production

The production `ConfigUpdater` uses `mode: PullRequest`. The controller pushes
the rendered change to `configupdater/<name>` and opens a merge request whose
description it generates entirely itself: old and new configuration digests, a
per-workload diff (`~ checkout-v2: "false" -> "true"`), the result of the schema
check, and a note that merging restarts pods. A platform engineer merges it.

#### Story 4: Pass a secret to the application without editing the manifest

The server reads its variables only from `--var NAME=value` arguments. A
developer needs `ARENA_PAYMENT_KEY`, which already exists in the secret store
and is projected into the pod through `envFrom`. They add the name to
`passthrough`. The controller renders
`--var ARENA_PAYMENT_KEY=$(ARENA_PAYMENT_KEY)` and the kubelet expands it at
container start. The name must match `policy.allowPassthrough`, so the
developer cannot expose other keys from the same secret, such as the database
password.

#### Story 5: Stop the controller during an incident

An operator sets `spec.suspend: true`. The controller stops writing and keeps
reporting status. The operator reverts the offending commit in the GitOps
repository and resumes once a fixed configuration has been published.

### Notes, Constraints and Caveats

- No cluster feature gates are required; the controller only talks to the
  registry and to Git.
- The registry MUST implement the OCI 1.1 referrers API (for example Harbor
  2.8 or later). Copying images with tools that drop referrers (for example
  `skopeo copy`) loses the flag schema; promote with `oras cp -r`.
- Values are rendered verbatim. The controller does not translate booleans:
  if the application only treats `"on"` as enabled, write `"on"`.
- Removing a flag needs two steps: remove it from `app-config.yaml` first and
  from the code afterwards. Otherwise the image updater may deploy an image
  that no longer knows a flag the configuration still sets. The `lint` command
  in CI catches this before the image is published (see [CI contract](#ci-contract)).
- The pull request gate is a review aid, not a security boundary. A developer
  can always change a flag's default in code and ship it as an image update.

### Risks and Mitigations

| Risk | Mitigation |
|---|---|
| Configuration ahead of the image causes a crash loop | Flag schema check with `schemaCheck: Enforce`; nothing is written until the deployed image satisfies it. `configupdater lint` in CI. |
| Anyone who can write a `ConfigUpdater` borrows the controller's credentials | Controller guardrails that a CR cannot override: allowed hosts, Secret scoping annotations, forced pull requests on protected branches. CRs live in the controller namespace, writable only by the platform team. |
| Deny lists miss infrastructure flags | Flags, env and passthrough are deny-by-default; an allow list is required. |
| Developer shadows an `envFrom` value or a `$(VAR)` reference with an env entry | Env names MUST NOT collide with passthrough names or `$(VAR)` references in the container; a built-in list of reserved names (loader, proxy, TLS, runtime options) is always rejected. |
| Developer reads a secret through `$(VAR)` expansion | `$(` is rejected in values; `passthrough` is the only way to emit a reference and is restricted by `allowPassthrough`, empty by default. |
| Forged "latest" artifact pins the controller | Ordering by a CI-assigned sequence number in the tag, not by client-supplied annotations; push rights restricted to CI on protected refs; immutable tags. |
| Forged or duplicate flag schema | More than one schema referrer for an image is treated as an error. |
| Oversized or malicious input breaks the controller or the GitOps engine | Strict size limits, YAML 1.2 parsing with aliases rejected, control and bidirectional characters rejected. |
| Text from developers is used to inject pull request commands | Pull request title and description contain only controller-generated text. |

## Drawbacks

- The controller generates Kustomize patches and has to resolve container
  indices, which is more machinery than letting the application read a file.
- Every flag change restarts pods.
- Projects need CI changes: publish, attach a schema, lint.
- Kustomize only. Helm-based deployments are not covered.

## Alternatives

1. **Mount the configuration as an image volume** and let the application read
   it. The controller becomes trivial (bump a reference), but it needs
   Kubernetes 1.33+ with the `ImageVolume` feature gate, application changes,
   and reviewers only see a digest change. Better suited to larger data files.
2. **Have CI commit to the GitOps repository directly.** No controller, but
   every application pipeline needs write access to the deployment repository,
   and there is no single place to enforce policy or compatibility.
3. **Existing tools.**
   - *argocd-image-updater*: tracks images, not arbitrary artifacts; its
     `newest-build` strategy relies on image metadata that ORAS artifacts lack.
   - *Argo CD OCI sources*: can sync manifests from an artifact, but the
     deployed version is no longer recorded in Git and there is no
     compatibility check.
   - *Flux OCIRepository*: close in spirit, but it means running a second
     GitOps engine next to Argo CD.
   - *Kargo*: full promotion pipelines; much heavier than this problem
     needs, and warehouses do not subscribe to arbitrary OCI artifacts.
   - *Score*: describes workloads and generates manifests; it does not watch
     or version configuration.

## Implementation History

- 2026-12-13: Proposal drafted.
