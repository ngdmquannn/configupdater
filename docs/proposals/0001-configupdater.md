---
title: ConfigUpdater
authors:
  - "@ngdmquannn"
status: provisional
creation-date: 2026-12-13
last-updated: 2026-12-20
api-version: configupdater.ngdmquannn.github.io/v1alpha1
---

# ConfigUpdater: app-owned runtime configuration delivered as OCI artifacts, written back to Git

The key words MUST, MUST NOT, SHOULD, SHOULD NOT and MAY are to be interpreted as described in [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119).

## Table of Contents

- [Summary](#summary)
- [Motivation](#motivation)
  - [Goals](#goals)
  - [Non-Goals](#non-goals)
- [Proposal](#proposal)
  - [User Stories](#user-stories)
  - [Notes, Constraints and Caveats](#notes-constraints-and-caveats)
  - [Risks and Mitigations](#risks-and-mitigations)
- [Design Details](#design-details)
  - [Overview](#overview)
  - [AppConfig file format](#appconfig-file-format)
  - [ConfigUpdater API](#configupdater-api)
  - [Controller guardrails](#controller-guardrails)
  - [CI contract](#ci-contract)
  - [Reconciliation](#reconciliation)
  - [Rendering and write-back](#rendering-and-write-back)
  - [Alert rules](#alert-rules)
  - [Pull request mode](#pull-request-mode)
  - [Validation rules](#validation-rules)
  - [Rollback and suspend](#rollback-and-suspend)
  - [Security model](#security-model)
  - [Observability](#observability)
  - [Distribution and installation](#distribution-and-installation)
  - [Test Plan](#test-plan)
  - [Graduation Criteria](#graduation-criteria)
- [Drawbacks](#drawbacks)
- [Alternatives](#alternatives)
- [Implementation History](#implementation-history)

## Summary

Application developers own a set of runtime flags, arguments and environment variables that belong to application logic rather than to infrastructure: feature toggles, event switches, cheat or debug modes, timeouts. In a typical GitOps setup these values live in the deployment repository, which the platform team owns, so changing a single flag means a ticket. When the values are baked into the image instead, changing one means a full image build.

ConfigUpdater moves these values back to the application repository. Developers declare them in an `app-config.yaml` file. CI publishes the file as an OCI artifact next to the image. A Kubernetes controller, modelled on [argocd-image-updater](https://github.com/argoproj-labs/argocd-image-updater), watches the artifact, validates it, and writes it back to the GitOps repository as a Kustomize Component, either as a direct commit or as a pull request. The GitOps engine (Argo CD, Flux) then rolls the change out as usual.

Before writing anything, the controller checks that every flag in the new configuration is understood by the image that is currently deployed. It reads this from a *flag schema* that CI attaches to the image as an OCI referrer.

Until the controller ships, a CI job runs the same rendering and validation, without the flag schema check, and publishes the result as a merge request or as an OCI artifact of the GitOps tree ([decision 0002](../decisions/0002-render-in-ci.md)).

The same CI path renders Prometheus alerting and recording rules that developers own into one PrometheusRule per environment, scoped to the environment's namespace ([decision 0004](../decisions/0004-alert-rules-per-environment.md)).

## Motivation

- Flag changes are application changes, but they are reviewed and merged by people who do not own the application.
- Rebuilding an image to flip a flag is slow and wasteful, and it couples two release cadences that have no reason to be coupled.
- Some servers only read runtime variables from repeated arguments such as `--var NAME=value`. Even values stored in a secret manager then have to be listed one by one in the manifest as `--var NAME=$(NAME)`, and every new variable is another manifest change.
- Go programs that use the standard `flag` package exit with status 2 on an unknown flag. A configuration that gets ahead of the image does not degrade gracefully; it crash-loops.

### Goals

- Developers can add, change and remove flags, arguments and environment variables without a ticket, and without an image build when only values change.
- Configuration has its own version stream, independent of the image, with an automated compatibility check against the deployed image.
- Git stays the source of truth: every change is a commit, audit and rollback work as they already do, and the GitOps engine's self-heal never fights the controller.
- Protected environments receive changes as pull requests with a readable, controller-generated diff.
- Developers cannot touch infrastructure (images, resources, addresses, credentials) through this channel, and cannot read secrets they could not read before.
- Developers change their alert rules without a ticket, and each environment receives a checked copy whose alerts route only to its own namespace.

### Non-Goals

- **Image updates.** Use argocd-image-updater, Flux image automation or your CI. ConfigUpdater reads the deployed image; it never changes it.
- **Configuration files and game data** (large JSON or tuning bundles). These are better served by mounting OCI artifacts as [image volumes](https://kubernetes.io/docs/tasks/configure-pod-container/image-volumes/) and may be covered by a later proposal.
- **Hot reload.** A flag change is a pod template change and therefore a rolling restart.
- **Secret values.** Secrets stay in the existing secret store. ConfigUpdater can reference a secret by name (see `passthrough`) but never handles a value.
- Deployment targets outside Kubernetes, such as Docker Compose. Without a GitOps engine there is nothing to sync a write-back commit, so the model does not carry over.
- **PromQL parsing.** Alert expressions are handled as text, with a lexer pass for brackets, ranges and `__name__` matchers; `promtool` in CI checks their syntax ([decision 0004](../decisions/0004-alert-rules-per-environment.md)).
- Alertmanager configuration and alert routing, which stay with the platform team.
- Webhooks, a UI, multi-cluster fan-out. Signature verification, GitHub pull requests and Helm values write-back are planned for later releases (see [Graduation Criteria](#graduation-criteria)).

## Proposal

### User Stories

#### Story 1: Flip an existing flag in a development environment

A developer changes `ARENA_LOADTEST: "off"` to `"on"` and commits only `app-config.yaml`. CI skips the image build and pushes `app-config:dev-1043-e5f6a7b8`. Within one reconcile interval the controller renders the change into every `shard-*/app-config/` directory and commits it. Argo CD syncs and the shards restart with the new value.

#### Story 2: Introduce a new flag together with the code that reads it

A commit adds the `-checkout-v2` flag to a Go service and sets it in `app-config.yaml`. CI builds the image, attaches a flag schema that contains `checkout-v2`, and pushes the configuration. The controller sees that the deployed image does not know `checkout-v2` yet, reports `Ready=False, reason=SchemaMismatch`, and writes nothing. Once the image updater deploys the new image, the next reconcile passes the check and the configuration is committed. The old image never receives the new flag.

#### Story 3: Enable a flag in production

The production `ConfigUpdater` uses `mode: PullRequest`. The controller pushes the rendered change to `configupdater/<name>` and opens a merge request whose description it generates entirely itself: old and new configuration digests, a per-workload diff (`~ checkout-v2: "false" -> "true"`), the result of the schema check, and a note that merging restarts pods. A platform engineer merges it.

#### Story 4: Pass a secret to the application without editing the manifest

The server reads its variables only from `--var NAME=value` arguments. A developer needs `ARENA_PAYMENT_KEY`, which already exists in the secret store and is projected into the pod through `envFrom`. They add the name to `passthrough`. The controller renders `--var ARENA_PAYMENT_KEY=$(ARENA_PAYMENT_KEY)` and the kubelet expands it at container start. The name must match `policy.allowPassthrough`, so the developer cannot expose other keys from the same secret, such as the database password.

#### Story 5: Stop the controller during an incident

An operator sets `spec.suspend: true`. The controller stops writing and keeps reporting status. The operator reverts the offending commit in the GitOps repository and resumes once a fixed configuration has been published.

### Notes, Constraints and Caveats

- No cluster feature gates are required; the controller only talks to the registry and to Git.
- The registry MUST implement the OCI 1.1 referrers API (for example Harbor 2.8 or later). Copying images with tools that drop referrers (for example `skopeo copy`) loses the flag schema; promote with `oras cp -r`.
- Values are rendered verbatim. The controller does not translate booleans: if the application only treats `"on"` as enabled, write `"on"`.
- Removing a flag needs two steps: remove it from `app-config.yaml` first and from the code afterwards. Otherwise the image updater may deploy an image that no longer knows a flag the configuration still sets. The `lint` command in CI catches this before the image is published (see [CI contract](#ci-contract)).
- The pull request gate is a review aid, not a security boundary. A developer can always change a flag's default in code and ship it as an image update.
- Alert rules are scoped by rewriting their expressions, not by a cluster setting. The platform guarantees in [Alert rules](#alert-rules) MUST hold, and an alert whose result has no `namespace` label never fires.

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
| A developer's alert rule pages for another environment | Every expression is wrapped so its alerts route only to its own namespace; rules cannot set `namespace`. The rule can still read other namespaces' series. |
| An alert pages the wrong team | `alerts.labels.set` adds routing labels that rules cannot declare; rule labels are deny-by-default. Routing uses only platform-set or reserved labels, because labels an expression outputs are not checked. |
| An annotation template runs its own query | Annotations are parsed as Go templates and may call only allowlisted Prometheus template functions, without `query` and `tmpl`; label values cannot contain `{{`. |
| An expression escapes the wrap or overloads Prometheus | A lexer check proves brackets balance before wrapping; `__name__` matchers other than `=` with a literal, nested subqueries, ranges over `alerts.maxRange` and subquery resolutions under `1m` are rejected; each group gets `limit`; Prometheus sets a sample limit and a query timeout. |
| An alert never fires because its result dropped `namespace` | Not checked. Documented with a pattern for absence alerts; the failure is silent but never misroutes. |

## Design Details

### Overview

```mermaid
sequenceDiagram
    autonumber
    actor Dev as Developer
    participant CI
    participant Reg as OCI registry
    participant CU as configupdater
    participant Git as GitOps repository
    actor Ops as Platform team
    participant GE as GitOps engine

    Dev->>CI: commit app-config.yaml (and/or code)
    opt code changed
        CI->>CI: configupdater lint (app-config vs new flag schema)
        CI->>Reg: push image
        CI->>Reg: attach flag schema (referrer)
    end
    CI->>Reg: push app-config:<env>-<seq>-<sha>
    loop every interval
        CU->>Reg: newest config tag, schema of deployed image
        CU->>CU: render, validate, schema check
    end
    alt validation or schema check fails
        CU->>CU: write nothing, Ready=False, Event
    else mode Direct
        CU->>Git: commit <path>/app-config/
    else mode PullRequest
        CU->>Git: push configupdater/<name>, open or update MR
        Ops->>Git: review and merge
    end
    GE->>Git: sync
    GE->>GE: rolling update
```

### AppConfig file format

`app-config.yaml` lives at the root of the application repository. It is a file format read by the controller, not a cluster resource.

```yaml
apiVersion: configupdater.ngdmquannn.github.io/v1alpha1
kind: AppConfig
workloads:                    # keyed by container name
  server:
    flags:
      ARENA_LOADTEST: "off"
      ARENA_MATCH_TIMEOUT_MS: "3000"
    passthrough:
      - ARENA_PAYMENT_KEY
overrides:                    # keyed by spec.environment
  prod:
    server:
      flags:
        ARENA_MATCH_TIMEOUT_MS: "5000"
```

| Field | Type | Description |
|---|---|---|
| `workloads` | map[string]WorkloadConfig | Defaults for every environment. |
| `overrides` | map[string]map[string]WorkloadConfig | Per-environment values, merged key by key over `workloads`. |

Each `WorkloadConfig` has these fields:

| Field | Type | Description |
|---|---|---|
| `flags` | map[string]scalar | Rendered according to the workload's `render` settings in the `ConfigUpdater`. |
| `env` | map[string]scalar | Added to the container's `env`. Add-only. |
| `passthrough` | []string | Names whose values already exist in the pod environment (typically from `envFrom` a secret). Rendered like a flag whose value is `$(NAME)`. |

Values are scalars. They are rendered from their source text, so `"on"`, `on` and `"5000"` render as `on`, `on` and `5000`. The file is parsed as YAML 1.2, which means `on`, `yes` and `no` stay strings. Rendered arguments are sorted by name so that output is stable.

### ConfigUpdater API

`ConfigUpdater` is a namespaced resource in `configupdater.ngdmquannn.github.io/v1alpha1`. The controller only watches its own namespace (`configupdater-system` by default).

```yaml
apiVersion: configupdater.ngdmquannn.github.io/v1alpha1
kind: ConfigUpdater
metadata:
  name: arena-dev
  namespace: configupdater-system
spec:
  source:
    repository: registry.example.com/game/arena-config
    tagPattern: '^dev-(?P<seq>[0-9]+)-(?P<rev>[0-9a-f]{8})$'
    credentials:
      secretRef:
        name: registry-pull
  environment: dev
  writeBack:
    repository: https://git.example.com/game/arena-gitops.git
    branch: dev
    mode: Direct
    credentials:
      secretRef:
        name: arena-gitops-write
  policy:
    allowFlags: ["ARENA_*"]
    denyFlags: ["ARENA_SHARD_ID"]
    allowPassthrough: ["ARENA_PAYMENT_KEY", "ARENA_SHARD_ID"]
  targets:
    - path: "shard-*"
      workloads:
        - kind: Deployment
          nameSelector: "shard-*"
          container: server
          render:
            as: Args
            argTemplate: ["--var", "{name}={value}"]
          schemaCheck: Warn
  interval: 2m
```

#### Spec

| Field | Type | Required | Default | Description |
|---|---|---|---|---|
| `source.repository` | string | yes | | OCI repository holding the AppConfig artifacts. Its host MUST be in the controller's `allowedRegistries`. |
| `source.tagPattern` | string (RE2) | yes | | Tags that do not match are ignored. MUST contain a numeric named group `seq`, which orders tags: the highest `seq` wins. A named group `rev` is optional and informational; its value is shown in status and merge requests. |
| `source.credentials.secretRef.name` | string | no | | Registry credentials in the controller namespace. |
| `environment` | string | yes | | Selects `overrides.<environment>`. |
| `writeBack.repository` | string | yes | | GitOps repository. Its host MUST be in `allowedGitHosts`. |
| `writeBack.branch` | string | yes | | Target branch. |
| `writeBack.mode` | `Direct` \| `PullRequest` | yes | | Branches matching the controller's `protectedBranches` always use `PullRequest`, regardless of this field. |
| `writeBack.pullRequest.provider` | `GitLab` | when `PullRequest` | | `GitHub` is planned. |
| `writeBack.pullRequest.labels` | []string | no | | Labels for the merge request. |
| `writeBack.credentials.secretRef.name` | string | yes | | Git credentials. The Secret MUST carry the scoping annotations described in [Controller guardrails](#controller-guardrails). |
| `policy.allowFlags` / `denyFlags` | []glob | allow required if any flag is set | | Flag names. Deny wins over allow. |
| `policy.allowEnv` / `denyEnv` | []glob | allow required if any env is set | | Env names, matched case-insensitively. |
| `policy.allowPassthrough` | []glob | no | empty | Names that may be emitted as `NAME=$(NAME)`. Empty means passthrough is disabled. |
| `targets[].path` | string (glob) | yes | | Directory in the GitOps repository, relative to its root. Each matching directory is handled as its own target, so new directories are picked up automatically. |
| `targets[].workloads[].kind` | `Deployment` \| `StatefulSet` \| `DaemonSet` \| `Rollout` \| `Job` \| `CronJob` | yes | | `Rollout` is the Argo Rollouts kind. For `Job` and `CronJob`, see [Rendering and write-back](#rendering-and-write-back) ([decision 0003](../decisions/0003-job-and-cronjob-workloads.md)). |
| `targets[].workloads[].name` / `nameSelector` | string / glob | exactly one | | Workload selection within the target. |
| `targets[].workloads[].container` | string | yes | | Container name; also the key in `AppConfig.workloads`. |
| `targets[].workloads[].render.as` | `Args` \| `Env` | no | `Args` | `Args`: each flag is appended to the container arguments using `argTemplate`. `Env`: flags become env entries and are validated as env names (`allowEnv`/`denyEnv` and the env rules). |
| `targets[].workloads[].render.argTemplate` | []string | no | `["--{name}={value}"]` | Tokens emitted per flag, in order. `{name}` and `{value}` MUST each appear exactly once across the tokens. See the table below. |
| `targets[].workloads[].schemaCheck` | `Enforce` \| `Warn` \| `Off` | no | `Enforce` | See [Reconciliation](#reconciliation). |
| `interval` | duration | no | `2m` | Reconcile period. |
| `suspend` | bool | no | `false` | Stop writing; keep updating status. |
| `alerts` | object | no | | Alert rules for this environment, see [Alert rules](#alert-rules). `source` and `targets` stay required. |
| `alerts.path` | string | when `alerts` | | Directory in the GitOps repository, relative to its root, without `..` and not a glob. Output goes to `<path>/app-alerts/`. |
| `alerts.namespace` | string | when `alerts` | | The environment's namespace, a DNS-1123 label. Every expression is scoped to it. |
| `alerts.environments` | []string | when `alerts` | | Every environment a rule may skip. MUST contain the value of `environment`. |
| `alerts.severities` | []string | when `alerts` | | Allowed values of the `severity` label; at least one. |
| `alerts.minInterval` | duration | no | `30s` | Smallest group `interval` accepted. |
| `alerts.recordPrefix` | string | when `alerts` | | Prefix every `record` name starts with. MUST contain `:`, such as `api:`. |
| `alerts.maxRange` | duration | no | `7d` | Longest range or subquery range an expression may use. |
| `alerts.limit` | int | no | `100` | Written to each group's `limit`, from 1 to 10000. |
| `alerts.rule.name` / `namespace` | string | when `alerts` | | Name and namespace of the rendered PrometheusRule. |
| `alerts.rule.labels` | map[string]string | no | | Labels on the PrometheusRule object, such as the one the Prometheus rule selector expects. |
| `alerts.labels.set` | map[string]{value, reason} | no | | Labels added to every alerting rule. `reason` is required; values cannot contain `{{`. |
| `alerts.labels.allow` / `deny` | []glob | no | | Label names a rule may declare. Deny wins over allow; `severity` is always allowed on alerting rules. |

Secret references have no namespace field: Secrets are always read from the controller namespace.

Common `argTemplate` values:

| Convention | `argTemplate` | Rendered |
|---|---|---|
| GNU style (default) | `["--{name}={value}"]` | `--cart-ttl=30m` |
| Go `flag` package (also accepts the default) | `["-{name}={value}"]` | `-cart-ttl=30m` |
| JVM system properties | `["-D{name}={value}"]` | `-Dcart.ttl=30m` |
| Repeated key/value option | `["--var", "{name}={value}"]` | `--var`, `ARENA_ENV=dev` |

The template is set by the platform team in the `ConfigUpdater`, never by the `AppConfig`, and is also used to recognise flags that already exist in the base arguments.

#### Status

| Field | Type | Description |
|---|---|---|
| `observedGeneration` | int64 | Last generation processed. |
| `conditions` | []metav1.Condition | See below. |
| `desiredConfig` | `{tag, digest}` | Newest valid artifact. |
| `appliedConfig` | `{tag, digest}` | Artifact currently rendered on the target branch. |
| `lastCommit` | string | Last commit written by the controller. |
| `pullRequest` | `{url, branch}` | Open merge request, if any. |
| `lastReconcileTime` | metav1.Time | |

The controller sets a single `Ready` condition, in the style of Flux:

| Status | Reason | Meaning |
|---|---|---|
| True | `Succeeded` | Target branch matches `desiredConfig`. |
| False | `PullRequestPending` | A merge request with `desiredConfig` is open. |
| False | `Suspended` | `spec.suspend` is true. |
| False | `SchemaMismatch` | The configuration uses flags or env names the deployed image does not declare. |
| False | `SchemaNotFound` / `SchemaAmbiguous` | No flag schema, or more than one, is attached to the deployed image. |
| False | `PolicyViolation` | A [validation rule](#validation-rules) or policy entry rejected the configuration. |
| False | `GuardrailViolation` | The CR asks for something the controller guardrails forbid. |
| False | `SourceError` / `RenderError` / `GitError` | Registry, rendering or Git failure. |

Every transition to a failing reason also emits an Event whose message names the workload and the offending key.

### Controller guardrails

A `ConfigUpdater` chooses which repository and branch the controller writes to with credentials it holds. Writing a CR is therefore a privileged action, and the controller enforces limits that no CR can override. They are set by whoever installs the controller, through flags or a ConfigMap in the controller namespace:

| Setting | Effect |
|---|---|
| `allowedRegistries` | Hosts accepted in `source.repository`. |
| `allowedGitHosts` | Hosts accepted in `writeBack.repository`. |
| `protectedBranches` | Glob list. Matching branches are written only through pull requests. |
| `watchNamespace` | Only CRs in this namespace are reconciled. Defaults to the controller namespace. |

Git credential Secrets MUST be annotated with the repositories and branches they may be used for. A CR that references a Secret outside its scope is rejected with `GuardrailViolation`:

```yaml
metadata:
  annotations:
    configupdater.ngdmquannn.github.io/allowed-repositories: https://git.example.com/game/arena-gitops.git
    configupdater.ngdmquannn.github.io/allowed-branches: "dev,staging,configupdater/*"
```

### CI contract

1. **Publish the configuration** when `app-config.yaml` changes:
   ```sh
   oras push "$REPO:${ENV}-${CI_PIPELINE_IID}-${CI_COMMIT_SHORT_SHA}" \
     --artifact-type application/vnd.ngdmquannn.configupdater.appconfig.v1+yaml \
     app-config.yaml:application/vnd.ngdmquannn.configupdater.appconfig.v1+yaml
   ```
   The sequence number MUST increase monotonically per repository (a CI pipeline counter works). Push credentials SHOULD only be available to jobs on protected branches, and the registry SHOULD enforce tag immutability on this repository.
2. **Skip the image build** when nothing but `app-config.yaml` changed.
3. **Attach a flag schema** to every image that is built:
   ```sh
   oras attach "$IMAGE@$DIGEST" \
     --artifact-type application/vnd.ngdmquannn.configupdater.flagschema.v1+json \
     flagschema.json:application/vnd.ngdmquannn.configupdater.flagschema.v1+json
   ```
   `flagschema.json` lists what the binary understands: `{"flags": ["checkout-v2", ...], "env": ["FEATURE_NEW_LOBBY", ...]}`. How it is produced is up to the project: parse the output of `-help` for Go programs, export a constant list from the code, and so on.
4. **Lint before publishing the image**: `configupdater lint --schema flagschema.json --container api app-config.yaml` fails when the configuration sets something the new binary does not declare. A flag schema describes one image, so `--container` selects the matching key in `workloads`. This catches the flag-removal case before the image updater can deploy it.
5. **Render without the controller** (interim, see [decision 0002](../decisions/0002-render-in-ci.md)): a job in the GitOps repository's pipeline or in the application pipeline picks the AppConfig tag with the highest `seq`, runs `configupdater lint` and `configupdater render --source "$CONFIG_REPO:<tag>" --digest <digest>`, and publishes the tree as an OCI artifact or a merge request from `configupdater/<name>`. It MUST publish nothing when render fails or the tree is unchanged.
6. **Publish alert rules** when the rule file changes, to a repository of their own ([decision 0004](../decisions/0004-alert-rules-per-environment.md)):
   ```sh
   oras push "$ALERTS_REPO:${ENV}-${CI_PIPELINE_IID}-${CI_COMMIT_SHORT_SHA}" \
     --artifact-type application/vnd.ngdmquannn.configupdater.alertrules.v1+yaml \
     alert-rules.yaml:application/vnd.ngdmquannn.configupdater.alertrules.v1+yaml
   ```
   The rules of item 1 for the sequence number, push credentials and tag immutability apply.
7. **Render alert rules**: a job in the GitOps repository's pipeline picks the tag with the highest `seq` in `ALERTS_REPO`, a CI variable in v0.2.0 with no `ConfigUpdater` field yet, and, with pull access only, runs `promtool check rules --lint-fatal` on the developer's file, `configupdater render-alerts --source "$ALERTS_REPO:<tag>" --digest <digest> --rule-file <file>`, and `promtool` again on that file. In the GitLab example, `promtool` comes from the Prometheus release archive at `PROMTOOL_URL`, checked against `PROMTOOL_SHA256`, at the cluster's Prometheus minor version. Only then does a second job, `propose-mr.sh` with the alerts bot's token, push `configupdater-alerts/<name>` and open or update a merge request. It MUST publish nothing when either check fails or the tree is unchanged.

### Reconciliation

```text
cfg = the tag with the highest seq that matches source.tagPattern
      resolve its digest, fetch it with a size limit, parse it as strict YAML 1.2
merged = workloads, with overrides[spec.environment] merged on top

for each directory matching targets[].path:
    build the directory in-process with Kustomize (local files only)
    for each selected workload and container:
        desired = render(merged[container], workload.render)
        validate desired against guardrails, validation rules and policy
        image   = the container's image in the built output, resolved to a digest
        schema  = the flag-schema referrers of image
                  none: SchemaNotFound; more than one: SchemaAmbiguous
        Enforce: every name in desired must be in schema, else SchemaMismatch
        Warn:    a mismatch is only reported as an Event
        Off:     no check

if any check failed: write nothing for this ConfigUpdater
else: render <dir>/app-config/ for every directory
      if the tree changed: commit (Direct) or update the pull request
```

Failures are all-or-nothing per `ConfigUpdater`, so the target branch always reflects exactly one configuration digest. Because the schema check reads the image from the built output, a later image update re-triggers the check without any coordination with the image updater.

### Rendering and write-back

- The controller owns `<dir>/app-config/` and nothing else. The directory is a Kustomize `Component`: a `kustomization.yaml` plus one JSON 6902 patch per workload. The platform team enables it once per overlay with `components: [app-config]`.
- For alert rules, `render-alerts` also owns `<alerts.path>/app-alerts/`, a plain Kustomization, not a Component ([decision 0004](../decisions/0004-alert-rules-per-environment.md)).
- Writing a Component is one implementation of an internal write-back interface. Writing to Helm values files, planned for `v1beta1`, will be a second one; the reconciliation and validation steps stay the same.
- Each kind has one containers path: `spec.template.spec.containers`, or `spec.jobTemplate.spec.template.spec.containers` for a `CronJob`. Reading the base manifest, every patch operation and the check after rendering use that path. Only `containers` is patched; init and ephemeral containers are not. A kind without a path is an error.
- Each patch starts with a `test` operation that pins the container name at the resolved index, followed by `add` operations that append to `args` or `env` (creating the list first when the base has none). If someone reorders containers, the build fails loudly instead of patching the wrong container. Strategic merge is not used because it cannot merge `env` by name on custom resources such as `Rollout`.
- The tree is rendered from scratch on every reconcile. If the output is byte-identical, nothing is committed.
- The controller MUST refuse to write through symlinks, MUST refuse target paths that are absolute or contain `..`, and MUST build with remote resources disabled.
- Commits are authored by a dedicated identity (for example `configupdater[bot]`) and titled `config(<name>): <tag>`, or `alerts(<name>): <tag>` for alert rules.

Jobs and CronJobs ([decision 0003](../decisions/0003-job-and-cronjob-workloads.md)) need care from the GitOps engine, which ConfigUpdater does not configure. Observed with Argo CD 3.6.3 and its default client-side apply (`ServerSideApply=true` was not tested and is expected to fail with `field is immutable` too):

- A Job's pod template is immutable, so the engine has to delete and re-create the Job to apply new arguments. In Argo CD, the Job needs `argocd.argoproj.io/sync-options: Force=true`. Without it, the sync fails with `field is immutable` while the application still reports Healthy.
- A hook Job is not diffed. A change to it alone leaves the application Synced and the Job on its old arguments, until a sync that also changes a tracked resource, or a manual sync.
- `Replace=true` alone always fails; `Force=true,Replace=true` re-runs the Job on every sync. `ttlSecondsAfterFinished` makes self-heal re-create the Job each time the TTL deletes it.
- A `CronJob` syncs without options. A change applies to the Jobs it creates afterwards, not to one already running.
- ConfigUpdater adds nothing to the base manifest for this, and `render` prints no warning about it.

### Alert rules

Developers own their alerting and recording rules; the platform team owns where they run and how alerts are routed ([decision 0004](../decisions/0004-alert-rules-per-environment.md)). `configupdater render-alerts` renders one developer rule file into one PrometheusRule for the `ConfigUpdater`'s environment. It reads `alerts` and never `targets`, and `render` never reads `alerts`, so neither can block the other.

The platform team adds `alerts` to the `ConfigUpdater` of each environment:

```yaml
spec:
  environment: prod
  alerts:
    path: alerts/api-prod
    namespace: api-prod
    recordPrefix: "api:"
    environments:
      - dev
      - qc
      - staging
      - prod
    severities:
      - critical
      - warning
    rule:
      name: api-prod
      namespace: monitoring
      labels:
        release: prometheus
    labels:
      set:
        team:
          value: api
          reason: routing keys on team; without it the platform default is paged
        cluster:
          value: cluster-a
          reason: routing and access control key on cluster, namespace and team
      allow:
        - app_*
      deny:
        - app_internal
```

In v0.2.0 the alert rules artifact comes from the repository the CI variable `ALERTS_REPO` names (see [CI contract](#ci-contract)); `alerts` has no field for it yet.

The developer writes a standard Prometheus rule file, `alert-rules.yaml`, shared by every environment. A rule skips environments with the label `configupdater_skip_envs`:

```yaml
groups:
  - name: api-alerts
    interval: 1m
    rules:
      - alert: ApiSlowerThanBaseline
        expr: api:request_latency_p95_ms / api:request_latency_p95_ms:median7d > 2
        for: 10m
        labels:
          severity: warning
          configupdater_skip_envs: "dev,qc"
        annotations:
          summary: p95 latency is twice the 7-day baseline
```

For one environment, `render-alerts`:

1. Runs the checks in [Validation rules](#validation-rules), including the lexer check that every `expr` balances its parentheses, brackets and braces outside strings and `#` comments. Without it, an expression such as `up) or (vector(1)` would escape the wrap.
2. Leaves out each rule whose `configupdater_skip_envs` names the environment and lists it in a comment, such as `# skipped in dev: ApiSlowerThanBaseline`. The label is removed from every output.
3. Wraps every `expr`, recording rules included, after trimming white space around it. The newline before `)` keeps a trailing `# comment` from swallowing the parenthesis:
   ```text
   (
   api:request_latency_p95_ms / api:request_latency_p95_ms:median7d > 2
   ) and on (namespace) label_replace(vector(1), "namespace", "api-prod", "", "")
   ```
4. Adds `alerts.labels.set` to alerting rules only. On a recording rule, a label would change the identity of the series it writes.
5. Sets each group's `limit` to `alerts.limit`, so a rule whose result grows past it fails that evaluation.
6. Drops a group that has no rules left.

The wrap limits what a rule outputs, so its alerts route only to its own namespace. It doesn't limit what each selector reads: a rule can still read every namespace's series. A rule that joins gateway metrics, which carry the gateway's namespace, and derives `namespace` with `label_replace` keeps working. Per-environment thresholds are two rules whose skip lists don't overlap.

The label policy covers the labels a rule declares. It doesn't cover the labels an expression outputs, for example through `label_replace`, which is why guarantee 4 below limits what routing may use.

**Outputs.** `<alerts.path>/app-alerts/` is a plain Kustomization, not a Component, with two files, each starting with the header that `render` writes:

- `kustomization.yaml`: kind `Kustomization`, `resources: [prometheusrule.yaml]`
- `prometheusrule.yaml`: the PrometheusRule named `alerts.rule.name` in `alerts.rule.namespace`, with `alerts.rule.labels`; expressions are written as literal blocks (`expr: |`)

With `--rule-file FILE`, `render-alerts` also writes the rendered groups as a plain rule file, holding only `groups` and no `configupdater_` label. CI runs `promtool check rules --lint-fatal` on it and on the developer's file.

**Failures.** Problems use the format of `lint`, `file: environment/group/rule: message`. On any problem, nothing is written:

| Kind | Example | Exit status |
|---|---|---|
| Invalid file: YAML, unknown field, limits | `alert-rules.yaml: line 3: YAML anchors and aliases are not allowed` | 1 |
| Policy: the checks in [Validation rules](#validation-rules) | `alert-rules.yaml: prod/api-alerts/ApiErrorRateHigh: label cluster is set by the platform` | 1 |
| Usage or I/O, or no `alerts` | `spec.alerts is not set` | 2 |
| Invalid PromQL | reported by `promtool`, which the render job runs before and after `render-alerts` | the render job fails |

A skipped rule is not a failure: it is listed in the output's comment and in the summary line on standard output.

**Platform guarantees.** The wrap scopes a rule only when the platform team keeps these:

1. Prometheus selects PrometheusRules in `alerts.rule.namespace` that carry `alerts.rule.labels`, and doesn't set `enforcedNamespaceLabel` there.
2. Each environment's series carry `namespace=<alerts.namespace>`, or the rule derives it. `honorLabels` stays on for kube-state-metrics and cAdvisor, and off for application ServiceMonitors and PodMonitors, so an application can't export series labelled with another namespace.
3. Each `app-alerts/` directory is listed only by the monitoring kustomization an Argo CD Application syncs on the cluster hosting that environment.
4. Alertmanager routes, inhibitions and silences use only platform-set or reserved labels: `alerts.labels.set` keys such as `team` and `cluster`, `namespace`, `alertname`, and `severity`, whose values are limited to `alerts.severities`.
5. Prometheus sets `--query.max-samples` and `--query.timeout`, which bound every rule evaluation.
6. The render job runs in the GitOps repository's pipeline ([decision 0002](../decisions/0002-render-in-ci.md)).
7. Label values, external labels and the external URL are at most 1 KiB, for example with `label_value_length_limit` in every scrape config. The annotation size estimate assumes it.

**Never fires.** A rule whose result has no `namespace` label, such as an aggregation that drops it or a bare `absent()`, never fires. Nothing checks for this; it is silent but never routes to another namespace. For an absence alert, keep `namespace` in the result:

```promql
group by (namespace) (kube_namespace_labels{namespace=~".+"})
  unless on (namespace) group by (namespace) (up{job="api"})
```

Each environment's rule evaluates its inner expression across every namespace on the cluster, so a cluster hosting three environments evaluates it three times.

### Pull request mode

- There is at most one open configuration merge request per `ConfigUpdater`, from the fixed branch `configupdater/<metadata.name>`, and at most one alert merge request, from `configupdater-alerts/<metadata.name>`. Newer artifacts force-push the branch with a lease on the commit last fetched; an artifact with a lower `seq` than the one the branch proposes never replaces it.
- With GitLab, the merge request is created and updated through [push options](https://docs.gitlab.com/ee/user/project/push_options.html), so the bot needs only a Developer token with `write_repository`, not `api`.
- Title and description are built from controller-generated text only: digests, the source commit SHA, the per-workload diff, the schema check result. Developer-controlled text such as commit messages is never included, which rules out quick-action injection.
- A merge request closed without merging is not reopened for the same digest.
- The `configupdater/*` and `configupdater-alerts/*` branches SHOULD be protected so that only the bot can push to them.
- Alert merge requests ([alert rules](#alert-rules)) list only the source reference, the digest, the GitOps commit and the changed directories, never rule names, expressions, labels or annotations.
- Alert merge requests MAY merge automatically ([decision 0005](../decisions/0005-alert-merge-requests-merge-automatically.md)). With `AUTO_MERGE=1`, `propose-mr.sh` adds the push option `merge_request.merge_when_pipeline_succeeds`, or `merge_request.auto_merge` on newer GitLab versions, as `AUTO_MERGE_OPTION` selects. Configuration merge requests MUST NOT: `AUTO_MERGE=1` with kind `config` is a usage error, exit status 2.
- Before an alert merge request merges automatically, five gates pass:
  1. `promtool check rules --lint-fatal` on the developer's file, `render-alerts`, and `promtool` on the rendered rules, in the render job of the protected-branch pipeline, before any push.
  2. `propose-mr.sh` refuses to push a diff outside `**/app-alerts/kustomization.yaml` and `**/app-alerts/prometheusrule.yaml`, and runs the checks of gate 3 on its commit before it pushes.
  3. An `alerts-mr-check` job in the merge request pipeline reads `alerts.path`, `alerts.rule.name` and `alerts.rule.namespace` from the `ConfigUpdater` file at the merge request's diff base. It allows only added or modified regular files `<alerts.path>/app-alerts/kustomization.yaml` and `prometheusrule.yaml`, each with the header `render-alerts` writes: a `kustomization.yaml` of fixed content and one PrometheusRule document with that name and namespace.
  4. The project settings "Pipelines must succeed" on and "Skipped pipelines are considered successful" off. `propose-mr.sh` reads both through the GitLab API and refuses `AUTO_MERGE=1` otherwise.
  5. An `alerts-bot-check` job in every merge request pipeline fails a pipeline the alerts bot started from any branch but `configupdater-alerts/<name>` for a name in `ALERTS_CU_FILES`. A `workflow:` rule runs no branch pipeline for `configupdater/*` and `configupdater-alerts/*`, so only merge request pipelines, which run both checks, count for "Pipelines must succeed".
- With `AUTO_MERGE=1`, alert merge requests MUST come from a separate alerts bot, `configupdater-alerts/*` MUST be pushable only by that bot, the bot MUST be allowed to merge into the target branch, and the project's CI configuration path SHOULD point at a file in a separate project. GitLab Free can't limit a branch to one user, so leave `AUTO_MERGE` unset there.

### Validation rules

These always apply and cannot be relaxed by `policy`:

- Names: flags and passthrough MUST match `^[A-Za-z0-9][A-Za-z0-9._-]*$`; env names MUST match `^[A-Za-z_][A-Za-z0-9_]*$`. A leading dash is rejected rather than stripped, so the same name is used for policy checks, duplicate detection and rendering. Workload and environment names MUST be DNS-1123 labels.
- Values: at most 256 bytes; no control characters, no format characters (Unicode category Cf, which includes the bidirectional and zero-width characters), no line or paragraph separators, no `$(`.
- Limits: at most 64 entries per workload, 64 workloads, 64 environments, 8 KiB of rendered patch per workload, 64 KiB per artifact. YAML anchors, aliases, merge keys (`<<`) and explicit tags are rejected.
- Duplicates: a flag already present in the base arguments (parsed according to `argTemplate`) or an env name already present in the base container is rejected. The controller only adds. When the template's name token starts with `-` or `--`, every spelling counts as present (`-name`, `--name`, `-name=value`, `--name=value`, `-name value`), because Go's `flag` package accepts all of them and keeps the last value.
- Env collisions: an env name MUST NOT equal any passthrough name or any `$(NAME)` referenced anywhere in the container.
- Passthrough: names are checked against `allowPassthrough` only; `allowFlags` and `denyFlags` don't apply to them. Passthrough is rejected for workloads with `render.as: Env`, where `NAME=$(NAME)` would reference itself; project the secret with `envFrom` instead.
- Reserved env names are always rejected, in any letter case, including `LD_*`, `DYLD_*`, `*_PROXY`, `SSL_CERT_*`, `JAVA_TOOL_OPTIONS`, `JDK_JAVA_OPTIONS`, `_JAVA_OPTIONS`, `NODE_OPTIONS`, `NODE_EXTRA_CA_CERTS`, `GODEBUG`, `GLIBC_TUNABLES`, `GCONV_PATH`, `SSLKEYLOGFILE`, `BASH_ENV`, `PYTHONPATH`, `PYTHONSTARTUP`, `PERL5OPT`, `RUBYOPT`, `PATH` and `HOME`.
- Values that look like credentials (common token prefixes anywhere in the value, AWS key IDs, JWTs, private key headers) are rejected. This is a safety net; the primary control is a secret scanner in CI.

Alert rule files ([alert rules](#alert-rules)) get these checks, on the YAML and a lexer pass over each expression; `promtool` checks PromQL in CI:

- Format: strict YAML as for AppConfig; only `groups`; in each group only `name`, `interval` and `rules`; in each rule exactly one of `alert` and `record`. Annotations, `for` and `keep_firing_for` only on alerting rules.
- Groups: names unique and matching `^[A-Za-z0-9][A-Za-z0-9 ._:-]{0,127}$`; `interval` set and at least `alerts.minInterval`.
- Names: alerts match `^[A-Za-z_][A-Za-z0-9_]*$`, records `^[A-Za-z_:][A-Za-z0-9_:]*$` and start with `alerts.recordPrefix`; `ALERTS` and `ALERTS_FOR_STATE` are rejected. `for` and `keep_firing_for` are Prometheus durations.
- Alerts: a `severity` label from `alerts.severities` and a non-empty `annotations.summary`.
- Labels: `__*`, `namespace`, `alertname`, `configupdater_*` and every `alerts.labels.set` key are reserved. Other names must match `alerts.labels.allow` and not `alerts.labels.deny`. Label values cannot contain `{{`.
- Expressions: a lexer that knows quoted strings, backtick strings and `#` comments proves that parentheses, brackets and braces balance. A matcher on `__name__` is allowed only as `=` with a string literal, and a quoted label name can't contain escape sequences. Subqueries don't nest. Every range, subquery ranges included, is at most `alerts.maxRange`, and every subquery states a resolution of at least `1m`; `[1h:]` is rejected, because it falls back to the evaluation interval.
- Annotations: each is parsed with Go's `text/template/parse`, and may call only functions from an allowlist of Prometheus template functions. `query`, `tmpl` and `slice` are not on it; the first two would run their own query across every namespace. Prometheus expands annotations on every evaluation, so only text, action, `if` and `with` nodes are allowed: no `range`, variables, `define`, `template`, `block` or parenthesized pipelines. Numbers are plain decimals of at most 12 digits before the point and 3 after; strings are valid UTF-8. `printf` widths and precisions have at most two digits, float precisions one, and `%c`, `%U`, `%#x` and `%#X` are rejected. `if` and `with` take only scalar pipelines, without `and`, `or` or `index`, and a map such as `$labels` or `.` can't be printed. An estimate of the expanded size rejects an annotation above 48 KiB, so that none expands past 64 KiB while guarantee 7 below holds.
- Characters: no format characters (Unicode Cf), line or paragraph separators (U+2028, U+2029) or C1 control characters anywhere; no other control characters, except newline and tab in expressions and annotations.
- Rules: a file with no rules is rejected, because it would delete every alert of the environment.
- Paths: `alerts.path` is written in clean form and neither is nor passes through a symlink; its last directory is created on the first render when its parent exists.
- Skips: every name in `configupdater_skip_envs` is in `alerts.environments`, without duplicates. A rule that skips every environment is rejected.
- Limits: 64 KiB per file, 32 groups, 128 rules, 4 KiB per expression, 1 KiB per label or annotation value, 16 labels and 16 annotations per rule, 256 KiB of output.

### Rollback and suspend

- The normal rollback is a roll-forward: revert the change in the application repository, CI publishes a new artifact, the controller applies it.
- `spec.suspend: true` stops all writes. Operators can then revert the GitOps repository by hand without the controller undoing it.
- Pinning a specific artifact is intentionally not supported in `v1alpha1`; it tends to be forgotten. It can be revisited based on feedback.

### Security model

**Placement and RBAC.** The controller runs in its own namespace. It needs no ClusterRole at runtime and no access to application namespaces, because it only reads from the registry and writes to Git:

```yaml
rules:
  - apiGroups: ["configupdater.ngdmquannn.github.io"]
    resources: ["configupdaters"]
    verbs: ["get", "list", "watch"]
  - apiGroups: ["configupdater.ngdmquannn.github.io"]
    resources: ["configupdaters/status"]
    verbs: ["get", "update", "patch"]
  - apiGroups: [""]
    resources: ["secrets"]
    verbs: ["get"]            # read uncached; no list/watch
  - apiGroups: [""]
    resources: ["events"]
    verbs: ["create", "patch"]
  - apiGroups: ["coordination.k8s.io"]
    resources: ["leases"]
    verbs: ["get", "create", "update"]
```

Only the platform team should be able to create or edit `ConfigUpdater` objects; developers may be granted read access to see status.

**Credentials.**

| Credential | Minimum scope |
|---|---|
| Registry | Pull on the configuration and image repositories (referrers included). Not shared with the GitOps engine. |
| Git | `write_repository` on one GitOps repository, Developer role, scoped by Secret annotations. Not shared with the GitOps engine. |
| CI alerts bot | In the CI jobs, a separate project access token, `GITOPS_ALERTS_PUSH_TOKEN`: Developer role, `write_repository`, reaching only the alerts propose job. With `AUTO_MERGE=1`, its user, `ALERTS_BOT_USER`, may merge into the target branch; the configuration bot never may. |
| CI API read | Only with `AUTO_MERGE=1`: `GITOPS_API_TOKEN` with scope `read_api` on the GitOps project, so `propose-mr.sh` can read its merge settings. Same environment scope as the alerts bot's token. |
| CI push | Push on the configuration and alert rule repositories only, available to protected branches only. |
| CI image push | Push on the image repository, used only to attach flag schemas. Kept separate from the configuration push credential. |

**Alert merge requests that merge automatically** ([decision 0005](../decisions/0005-alert-merge-requests-merge-automatically.md)). With `AUTO_MERGE=1`, whoever holds the alerts bot's token can open a merge request that changes any path on the target branch and merge it. Mitigations:

- Point the GitOps project's CI configuration path at a file in a separate project, so a pushed branch can't drop `alerts-mr-check` or `alerts-bot-check`.
- `alerts-mr-check` allows only this `ConfigUpdater`'s `<alerts.path>/app-alerts/`, a fixed `kustomization.yaml` and one PrometheusRule with the configured name and namespace.
- `alerts-bot-check` keeps the alerts bot's merge requests to `configupdater-alerts/<name>` branches, for the names in `ALERTS_CU_FILES`.
- `propose-mr.sh` refuses `AUTO_MERGE=1` unless "Pipelines must succeed" is on and "Skipped pipelines are considered successful" is off, checked through the API.
- Require CODEOWNERS approval for every path outside `**/app-alerts/`, or write alert output to a separate GitOps repository.
- The Argo CD AppProject that syncs `app-alerts/` SHOULD allow only `monitoring.coreos.com/PrometheusRule` in the rule namespace.

A valid but noisy rule deploys unreviewed; the fix is a roll-forward of the rule file.

**Threats explicitly out of scope for v1alpha1.** Artifact provenance beyond registry access control (cosign verification is planned for `v1beta1`), and a malicious developer who changes flag defaults in code.

### Observability

- Structured logs for every decision: CR, artifact tag and digest, rendered diff hash, outcome, commit SHA or merge request URL.
- Prometheus metrics: `configupdater_reconcile_total{result}`, `configupdater_ready{name}`, `configupdater_schema_mismatch{name}`.
- Events on every failing transition.

### Distribution and installation

One container image, `ghcr.io/ngdmquannn/configupdater`, built for `linux/amd64` and `linux/arm64` on an Alpine base that runs as non-root UID 65532, so GitLab jobs get `/bin/sh`. It contains a single binary with four subcommands:

| Command | Used by | Purpose |
|---|---|---|
| `configupdater controller` | the cluster | Runs the reconciler. |
| `configupdater lint` | application CI | Validates `app-config.yaml` and checks it against a flag schema. |
| `configupdater render` | developers, CI | Renders the Component for a `ConfigUpdater` and a local checkout of the GitOps repository, so a change can be previewed before it is published. Until the controller ships, CI runs it before publishing the change ([decision 0002](../decisions/0002-render-in-ci.md)). |
| `configupdater render-alerts` | CI | Renders developer alert rules into a PrometheusRule for one environment, in `<alerts.path>/app-alerts/` ([decision 0004](../decisions/0004-alert-rules-per-environment.md)). |

The same binary is published as archives on GitHub releases for people who prefer not to run CI jobs in a container.

**Helm chart.** Published as an OCI artifact at `oci://ghcr.io/ngdmquannn/charts/configupdater`:

```sh
helm install configupdater oci://ghcr.io/ngdmquannn/charts/configupdater \
  --namespace configupdater-system --create-namespace \
  --set-json 'guardrails.allowedRegistries=["registry.example.com"]' \
  --set-json 'guardrails.allowedGitHosts=["git.example.com"]'
```

The chart installs the CRD, a Deployment, a ServiceAccount, the Role and RoleBinding from the [security model](#security-model) (namespace-scoped, in the release namespace), a ConfigMap with the guardrails, and a metrics Service. Main values:

```yaml
image:
  repository: ghcr.io/ngdmquannn/configupdater
  tag: ""                       # defaults to the chart appVersion
replicaCount: 1                 # >1 uses leader election
crds:
  install: true
  keep: true                    # helm.sh/resource-policy: keep on the CRD
guardrails:
  allowedRegistries: []         # empty means no ConfigUpdater can reconcile
  allowedGitHosts: []
  protectedBranches: ["main", "master", "prod", "production", "release/*"]
metrics:
  serviceMonitor:
    enabled: false
resources: {}
```

Pods run with the `restricted` Pod Security Standard: non-root, read-only root filesystem, no privilege escalation, all capabilities dropped, `RuntimeDefault` seccomp profile.

**Plain manifests.** Each release also attaches a rendered `install.yaml` for `kubectl apply` or use as a remote Kustomize base.

**Supply chain.** Images, the chart and release archives are signed with cosign keyless signing from the release workflow, and an SBOM is attached to each image.

### Test Plan

- **Unit**: rendering for `Env` and for each `argTemplate` shape, including passthrough; overrides merge; YAML 1.2 parsing (`on` stays a string); every validation rule, including leading dashes, case-insensitive env matching, reserved names and env collisions; tag ordering by `seq`; schema check outcomes, including missing and duplicate schemas.
- **Kustomize**: generated Components build against fixtures for Deployment, Rollout, Job and CronJob (a CronJob whose selected container is not the first, next to an initContainer of the same name), with and without existing `args`/`env`; the `test` operation fails when containers are reordered; symlinks, `..` and remote resources are refused.
- **Alert rules**: parsing, every check (unbalanced brackets inside and outside strings and comments, `__name__` matchers, nested subqueries, ranges and subquery resolutions, `recordPrefix`, template functions), the scope wrap with exact strings and with a trailing comment, group `limit`, skips, and `alerts.labels.set` on alerting rules only. The rendered example builds with Kustomize into two PrometheusRules, and CI runs `promtool check rules --lint-fatal` on it. The kind cluster has no PrometheusRule CRD, so there is no end-to-end case.
- **Controller** (envtest): conditions and reasons, Events, `suspend`, glob targets picking up new directories, guardrail violations.
- **End to end** (kind + zot or Harbor + Gitea or GitLab): push, attach, lint, direct commit, merge request lifecycle including force-push updates and the no-reopen rule.
- **End to end, CI path** (`hack/e2e/kind.sh`: kind, a plain-HTTP registry, Argo CD): render, OCI publish and sync, and rejected, unchanged and out-of-order configurations. A `Force=true` Job re-runs with new arguments after a change and not after a sync operation without one; a Job created from the CronJob gets the new arguments.

### Graduation Criteria

- **v1alpha1**: the API in this document; GitLab merge requests; container image, Helm chart and `install.yaml` published; used on at least one real project.
- **v1beta1**: cosign verification of configuration artifacts; GitHub pull requests; write-back to Helm values files for charts deployed by Argo CD or Flux; metrics and e2e tests in CI; API changes from v1alpha1 come with conversion.
- **v1**: no breaking API changes for two minor releases; operational documentation for suspend, roll-forward and migration.

## Drawbacks

- The controller generates Kustomize patches and has to resolve container indices, which is more machinery than letting the application read a file.
- Every flag change restarts pods.
- Every configuration change that reaches a selected `Force=true` Job re-runs it, and is expected to stop it first if it is still running (untested). For a migration Job, that means a new flag value re-runs the migration.
- Projects need CI changes: publish, attach a schema, lint.
- Kustomize only in `v1alpha1`. Helm-based deployments have to wait for the Helm values target in `v1beta1`.

## Alternatives

1. **Mount the configuration as an image volume** and let the application read it. The controller becomes trivial (bump a reference), but it needs Kubernetes 1.33+ with the `ImageVolume` feature gate, application changes, and reviewers only see a digest change. Better suited to larger data files.
2. **Have CI commit to the GitOps repository directly.** No controller, but every application pipeline needs write access to the deployment repository, and there is no single place to enforce policy or compatibility. In merge request form, an interim path with these costs kept, see [decision 0002](../decisions/0002-render-in-ci.md). Running the job in the GitOps repository's pipeline keeps write access out of application pipelines, but still gives up the controller's guardrails.
3. **Existing tools.**
   - *argocd-image-updater*: tracks images, not arbitrary artifacts; its `newest-build` strategy relies on image metadata that ORAS artifacts lack.
   - *Argo CD OCI sources*: can sync manifests from an artifact, but the deployed version is no longer recorded in Git and there is no compatibility check. An interim path with these costs kept, see [decision 0002](../decisions/0002-render-in-ci.md).
   - *Flux OCIRepository*: close in spirit, but it means running a second GitOps engine next to Argo CD.
   - *Kargo*: full promotion pipelines; much heavier than this problem needs, and warehouses do not subscribe to arbitrary OCI artifacts.
   - *Score*: describes workloads and generates manifests; it does not watch or version configuration.

## Implementation History

- 2026-12-13: Proposal drafted.
- 2026-12-13: Validation rules tightened while building `configupdater lint` ([decision 0001](../decisions/0001-tighter-validation-rules.md)).
- 2026-12-14: Render in CI ships in v0.1.0 before the controller, publishing a merge request or an OCI artifact ([decision 0002](../decisions/0002-render-in-ci.md)).
- 2026-12-20: `Job` and `CronJob` added to the workload kinds ([decision 0003](../decisions/0003-job-and-cronjob-workloads.md)).
- 2026-12-20: Alert rules rendered in CI into one PrometheusRule per environment ([decision 0004](../decisions/0004-alert-rules-per-environment.md)).
- 2026-12-20: Alert merge requests may merge automatically ([decision 0005](../decisions/0005-alert-merge-requests-merge-automatically.md)).
