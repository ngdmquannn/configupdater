# Render in CI and publish to Argo CD

v0.2.0 has no controller yet, so you run ConfigUpdater from CI jobs instead. The job picks the newest `app-config.yaml` from your registry, runs `configupdater lint` and `configupdater render` (for alert rules, `promtool`, `configupdater render-alerts` and `promtool` again), and publishes the result: as an OCI artifact that Argo CD syncs, or as a merge request against your GitOps repository. This page shows how to set up that job, point Argo CD at the artifact, read the job log, run Kubernetes Jobs and CronJobs under Argo CD, and render alert rules in GitLab CI. [Decision 0002](decisions/0002-render-in-ci.md) records why v0.1.0 works this way and what it gives up.

## How the job works

Every run does the same four steps:

1. [`render-newest.sh`](../examples/ci/render-newest.sh) lists the AppConfig tags that match `^<env>-[0-9]{1,18}-[0-9a-f]{7,40}$` and picks the highest `seq`, compared as a number. A tag pushed late by a slow pipeline never wins over a higher `seq`. It doesn't read `spec.source.tagPattern`.
2. It pulls that tag by digest and runs `configupdater lint`, then `configupdater render --source "$CONFIG_REPO:<tag>" --digest <digest>`. Render applies the policy and every [check](render.md#what-render-checks), and writes `app-config/` into the checkout. For alert rules, `RENDER_KIND=alerts` runs `promtool`, then `configupdater render-alerts`, then `promtool` on the rendered rules instead, as [Render alert rules in GitLab CI](#render-alert-rules-in-gitlab-ci) shows.
3. The job publishes the checkout in one of two flavors.
4. If the result equals what's already published, the job publishes nothing.

The two flavors are:

- **OCI artifact**: [`publish-oci.sh`](../examples/ci/publish-oci.sh) pushes the whole rendered tree, without `.git`, under an immutable tag such as `dev-43-85c737db`. Then it moves a tag that Argo CD follows, `MOVING_TAG`, usually the environment name (`dev`). Don't use it for an environment whose GitOps branch is protected.
- **Merge request**: the job commits the rendered files as `config(<name>): <tag>`, pushes the branch `configupdater/<name>` and opens or updates a merge request. A person merges it. Use it for any environment whose GitOps branch is protected. [Propose a merge request](#propose-a-merge-request) shows how the GitLab jobs do it.

The job can run in either of two pipelines:

- **The GitOps repository's pipeline** (recommended): the ConfigUpdater file, its policy and the publish credentials stay out of application pipelines. A schedule runs the job, and the application pipeline can start it sooner with a trigger. The [example jobs](../examples/ci/gitlab-render.yml) use this placement.
- **The application pipeline**: simpler when one team owns both repositories. The trade-off, from decision 0002: anyone who can edit that pipeline can publish the deploy tree, because the job holds the publish credentials. Deny-by-default, base protection and "never updates images" become advisory there.

The examples ship both flavors for GitLab CI in [`gitlab-render.yml`](../examples/ci/gitlab-render.yml) and for GitHub Actions in [`github-render.yml`](../examples/ci/github-render.yml). The header of each file lists the variables and project settings it needs.

### Propose a merge request

On GitLab, the merge request flavor runs as two jobs, so the job that parses developer YAML never holds a push token:

- **`configupdater-prod-render`** has no environment, so it gets the pull credential only. It runs `render-newest.sh` and hands on, as job artifacts, the rendered files, its output as `configupdater-render.out` and the stale patches render removed as `configupdater-deleted.txt`.
- **`configupdater-prod`** runs in the `configupdater-prod` environment with `GITOPS_PUSH_TOKEN`. It reads its scripts from the commit, never from the artifacts, takes only a `TAG=` and a `DIGEST=` line that match their patterns from the render output, deletes the listed patches and runs [`propose-mr.sh`](../examples/ci/propose-mr.sh).

`propose-mr.sh` then:

1. Proposes only when HEAD is the tip of `origin/PUBLISH_BRANCH`. A retried job for an older commit proposes nothing and exits 0.
2. Commits on top of HEAD only the files render writes, `**/app-config/kustomization.yaml` and `**/app-config/[!.]*.patch.yaml`, and stages nothing else. Among those, it refuses a file that isn't a regular file and any deletion except a stale patch.
3. Never replaces a branch that proposes a higher `seq`, and pushes nothing when the branch already holds the same tree.
4. Force-pushes `configupdater/<name>` with a lease on the commit it fetched, so a push that raced it fails instead of being overwritten.
5. Opens or updates the merge request through push options. The title and description hold generated text only: the source, tag, digest, GitOps commit and changed directories.

The token reaches Git through a credential helper that reads it from the environment, so it never shows up in a URL or an argument list. The GitHub example keeps these steps in the workflow; `propose-mr.sh` is for GitLab.

## Set up the job

You need three repositories: the configuration repository your application pipeline pushes `app-config.yaml` to, a publish repository for deploy trees (OCI flavor only) and the GitOps repository.

- **Configuration repository** (`registry.example.com/shop/api-config`): turn on tag immutability. `CONFIG_REPO` must equal the ConfigUpdater's `spec.source.repository`, or `render --check` later reports `out of date (header names another source)`.
- **Publish repository** (`registry.example.com/shop/deploy`): holds deploy trees and nothing else. Turn on tag immutability for every tag except `MOVING_TAG`, and give push access to the publish job's credential only. Anyone holding this push credential can publish any manifest, such as a new image or a privileged pod. That skips render, and Argo CD syncs it.
- **GitOps repository**: copy the five scripts from `examples/ci` into its `ci/` directory: `render-newest.sh`, `publish-oci.sh`, `propose-mr.sh`, `check-alerts-mr.sh` and `check-bot-mr.sh`, and merge them before you add the jobs. A team that publishes only OCI artifacts, with no merge requests and no alert jobs, needs only `render-newest.sh` and `publish-oci.sh`. With the `gitlab-render.yml` jobs, `alerts-bot-check` runs in every merge request pipeline and fails while `ci/check-bot-mr.sh` is missing from the target branch. Keep each ConfigUpdater file outside every overlay, such as `configupdater/dev.yaml`.

### Scope the credentials

Each job gets only what it uses:

- **Pull** on `CONFIG_REPO`: every job, for `render-newest.sh`
- **Push** on `PUBLISH_REPO`: the OCI job only
- **A project access token** with role Developer and scope `write_repository` on the GitOps repository: the GitLab propose job only, never its render job. The GitHub job uses `GITHUB_TOKEN` with `contents: write` and `pull-requests: write`.

Render parses YAML a developer wrote, so the examples run `render-newest.sh` under `env -i` with an allowlist. It gets `PATH`, `HOME`, `DOCKER_CONFIG`, `ORAS_FLAGS` and `TMPDIR`, and on GitLab the proxy and CA variables. Everything else is dropped, `CI_JOB_TOKEN` and the runner's tokens included. `DOCKER_CONFIG` is a throwaway directory that holds only the pull login, deleted after render. Only the publish step logs in with push access, using `--password-stdin`.

### GitLab settings

The GitLab jobs rely on these project settings:

- `PUBLISH_BRANCH` (`main` in the example) is a protected branch, and every credential is a protected, masked variable, so only pipelines on that branch see them. It's also the merge request's target branch.
- On Premium or Ultimate, protect `configupdater/*` with **Allowed to merge** set to **No one** and **Allowed to push and merge** set to the bot user of the project access token. Turn on **Allowed to force push**, because each newer configuration replaces the branch.
- On Free, leave `configupdater/*` unprotected. Free can only protect by role, so every Developer could push there. Protected variables also reach pipelines on protected branches, so a Developer could push an edited `.gitlab-ci.yml` to `configupdater/x` and read them. Before you merge, check that every commit on `configupdater/<name>` is the bot's. Anyone with Developer or write access can add commits under the generated title.
- `configupdater-dev` and `configupdater-prod` are protected environments, which need GitLab Premium or Ultimate. Scope each credential to the one environment whose job needs it. Then the OCI job never sees `GITOPS_PUSH_TOKEN` and the merge request job never sees `PUBLISH_PUSH_PASSWORD`.
- The `workflow:` rules at the top of `gitlab-render.yml` run no branch pipeline for `configupdater/*` and `configupdater-alerts/*`, only merge request pipelines. Merge them into your own `workflow:` rules, if you have any.
- In **Settings > CI/CD > Variables**, set **Minimum role to use pipeline variables** to **No one allowed**. It covers the triggers API too, so a trigger or schedule can't override `CONFIG_REPO`, `CONFIGUPDATER_URL` or any other variable.
- Keep `PUBLISH_REPO` out of the GitOps project's own container registry, or make sure `CI_JOB_TOKEN` can't push there. Every job of the project holds that token.
- A pipeline schedule on `PUBLISH_BRANCH`, every 15 minutes for example. A schedule or trigger token runs as the user who owns it. That user must be allowed to push or merge to `PUBLISH_BRANCH` and to deploy to the protected environment.

To render as soon as an AppConfig is published, add the optional `trigger-render` job from [`gitlab-ci.yml`](../examples/ci/gitlab-ci.yml) to the application pipeline. It needs a pipeline trigger token of the GitOps project. It passes no variables, so the token can start the render jobs but can't change what they do.

### GitHub settings

Each GitHub job uses a protected Environment, `configupdater-dev` or `configupdater-prod`, that allows only `main` to deploy. The Environment holds the registry credentials and variables. In a private repository, Environment secrets and branch policies need GitHub Pro, Team or Enterprise.

For the pull request job, turn on **Allow GitHub Actions to create and approve pull requests**. Protect `main`, the target branch, with required code owner review and required status checks. Required code owner review matters because that setting lets a workflow approve its own pull request. A pull request that `GITHUB_TOKEN` opens or updates starts no workflow. Its checks run only after someone closes and reopens it or pushes to it.

The example can't limit `configupdater/*` to this job. Every workflow on every branch shares `GITHUB_TOKEN`, and a ruleset can't name it as a bypass actor. Before you merge, check that every commit on `configupdater/<name>` is the bot's. Anyone with Developer or write access can add commits under the generated title. To harden this, push with a GitHub App token instead:

- Give the app **Contents** and **Pull requests** write access, and keep its key in the `configupdater-<env>` Environment.
- Add a ruleset on `configupdater/**` that restricts creations, updates and deletions, with only the app on the bypass list.

The app can force-push, and its pull requests start checks. Install the app on the GitOps repository only, and turn off **Allow GitHub Actions to create and approve pull requests** once the app pushes. Rulesets in a private repository need GitHub Pro, Team or Enterprise.

The workflow runs on a push to `main`, every 15 minutes and on `workflow_dispatch`. To start it from the application workflow, add a step that runs:

```sh
gh workflow run configupdater-render.yml --repo example/shop-gitops --ref main
```

Give that step a fine-grained token for the GitOps repository with only **Actions: write**. It can start, re-run, cancel or disable workflows and delete their runs, logs and artifacts, but it can't push code. Because the job logs are now your deployment record, alert on workflow disable and log deletion events in the audit log. The workflow takes no inputs, so the token can't change what it does.

The [proposal](proposals/0001-configupdater.md#pull-request-mode) says `configupdater/*` SHOULD be protected so only the bot can push. GitLab Free and the `GITHUB_TOKEN` example are the two exceptions above.

### Run one job per environment at a time

Jobs for one environment must never overlap. `publish-oci.sh` doesn't lock; it only notices when `MOVING_TAG` moved while it ran, and fails. Serialize the jobs in the CI platform:

- **GitLab**: `resource_group: configupdater-dev` on the job. To run waiting jobs in pipeline order, set the group's `process_mode` to `oldest_first` once, through `PUT /projects/:id/resource_groups/configupdater-dev`. A group exists only after a job that names it has run.
- **Timeouts**: the GitLab branch jobs time out after 15 minutes, so a registry or GitLab API that hangs can't hold the resource group while every schedule queues behind it. The merge request checks time out after 10.
- **GitHub**: `concurrency: {group: configupdater-dev, cancel-in-progress: false}`. A new run waits and replaces any run already waiting, which is fine because it renders the newest tag anyway.

### Fetch the whole history

In git mode, the default, `publish-oci.sh` publishes only when the checkout is the tip of `PUBLISH_BRANCH`. A retried job for an older commit publishes nothing and exits 0. To tell an older commit of the branch from a commit off it, it needs the branch history, so set `GIT_DEPTH: "0"` in GitLab or `fetch-depth: 0` in `actions/checkout`. With a shallow clone, a job can fail with:

```text
publish-oci: HEAD isn't on PUBLISH_BRANCH main; run this job in a branch pipeline (or fetch more history)
```

The same line appears when the job runs on a merge request's merge commit or on another branch. The render, publish and propose jobs never run in merge request pipelines. Only `alerts-mr-check` and `alerts-bot-check` do, and the `workflow:` rule runs no branch pipeline at all for `configupdater/*` and `configupdater-alerts/*`.

The artifact holds the files Git tracks, as committed, plus the files render writes: `**/app-config/kustomization.yaml` and `**/app-config/[!.]*.patch.yaml`, unless `.gitignore` excludes them. No other untracked file ships, so a `.netrc` or a stray YAML file in the checkout stays out.

## Point Argo CD at the artifact

An Application syncs the publish repository through an OCI source. Set these three fields:

- **`repoURL`**: `PUBLISH_REPO` with `oci://` in front
- **`targetRevision`**: `MOVING_TAG`
- **`path`**: the overlay inside the artifact, because the artifact holds the whole GitOps tree

For example:

```yaml
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: shop-api-dev
  namespace: argocd
spec:
  project: shop
  source:
    repoURL: oci://registry.example.com/shop/deploy
    targetRevision: dev
    path: dev
  destination:
    server: https://kubernetes.default.svc
    namespace: shop-dev
  syncPolicy:
    automated:
      prune: true
      selfHeal: true
    retry:
      limit: 2
```

Argo CD records the digest it synced in `.status.sync.revision`, so you can compare it with the `DIGEST=` line of the publish job.

Give Argo CD a pull-only credential for the publish repository in a Secret with `type: oci`. A Secret labelled `argocd.argoproj.io/secret-type: repository` matches the `repoURL` exactly:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: shop-deploy-oci
  namespace: argocd
  labels:
    argocd.argoproj.io/secret-type: repository
stringData:
  type: oci
  url: oci://registry.example.com/shop/deploy
  username: argocd-pull
  password: <pull-only token>
```

The AppProject should allow that one repository:

```yaml
spec:
  sourceRepos: ["oci://registry.example.com/shop/deploy"]
```

To cover several deploy repositories, label the Secret `repo-creds`, set its `url` to a prefix, and allow the prefix with `/**` in the AppProject. `/*` matches one path segment, so it doesn't permit a nested repository such as `team-a/deploy`. Use a prefix only for a path that holds nothing but deploy repositories. A prefix such as `oci://registry.example.com/shop/**` also matches `shop/api-config`, the configuration repository that application pipelines push to.

For a registry that serves plain HTTP only, such as the kind registry in the e2e test, add `insecureOCIForceHttp: "true"` to the Secret. Use it only for a local or test registry. Plain HTTP exposes the pull credential and lets anyone on the network path swap the artifact.

After `publish-oci.sh` moves the tag, the e2e test asks Argo CD to read it again right away:

```sh
kubectl -n argocd annotate application shop-api-dev argocd.argoproj.io/refresh=hard --overwrite
```

The [e2e test](#how-its-tested) checks this setup against the versions listed in [Running the e2e test](../CONTRIBUTING.md#running-the-e2e-test): the Application, an AppProject that allows only the deploy repository, and a `repository` Secret that holds the settings for it. It also checks that the AppProject refuses an Application for the configuration repository.

### Limit retries and alert on failed syncs

A sync that fails keeps the revision it started with, and a newer `MOVING_TAG` doesn't take over until that operation ends. Argo CD 3.6.3 behaves this way. End the running operation with `argocd app terminate-op shop-api-dev`. Set `syncPolicy.retry.limit`, as in the Application above, so a failed operation ends by itself. Then alert on sync failures in Argo CD: the CI job succeeded, so its log won't show them.

## Run Jobs and CronJobs with Argo CD

When the ConfigUpdater selects a Job or a CronJob, a new flag value reaches it through the same artifact. A Job's pod template is immutable, though, so Argo CD has to delete the Job and create it again. ConfigUpdater doesn't add anything to the base manifest for this: the platform team sets the sync option on each Job it selects.

The table shows what Argo CD 3.6.3 did on Kubernetes 1.35 when the AppConfig changed a selected Job's args. The Application used automated sync, self-heal and `retry.limit: 2`. Argo CD applied client-side, its default; `ServerSideApply=true` wasn't tested, and is expected to fail loudly with `field is immutable` too.

| The Job has | What Argo CD does |
|---|---|
| No sync option | The sync fails with `spec.template: ... field is immutable`. The app shows `OutOfSync` with a `SyncError` but stays Healthy, and the Job keeps its old args. |
| `argocd.argoproj.io/sync-options: Force=true` | Deletes and re-creates the Job, which runs with the new args. A sync without a change leaves the finished Job alone. |
| `argocd.argoproj.io/sync-options: Replace=true` | Every sync fails, because the Job controller's selector and labels are missing from the replacement. |
| `argocd.argoproj.io/sync-options: Force=true,Replace=true` | Re-creates and re-runs the Job on every sync, with or without a change. |
| `argocd.argoproj.io/hook: Sync` and `argocd.argoproj.io/hook-delete-policy: BeforeHookCreation` | Nothing, until another resource changes. See the warning below. |
| `ttlSecondsAfterFinished` | The TTL deletes the finished Job, the app goes `OutOfSync`, and self-heal creates it again. The Job re-runs shortly after each TTL expiry (TTL 20 s in the test). |

Use `Force=true` without `ttlSecondsAfterFinished`:

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: migrate
  annotations:
    argocd.argoproj.io/sync-options: Force=true
```

> **Warning**: Argo CD doesn't diff hook Jobs. When the AppConfig changes only a hook Job's args, the app stays `Synced` and Healthy, and no sync runs. The Job keeps its old args, and nothing tells you. The new args apply only at the next sync that changes a tracked resource, or at a manual sync.

With `Force=true`, every AppConfig change that reaches the Job's container re-runs it. If the Job is still running, Argo CD deletes it anyway, which stops its pods (the test didn't cover this case). For a migration Job, that means a new flag value runs the migration again, so select a Job only when that's what you want.

A migration Job usually has to finish before the Deployment rolls out. Give it `argocd.argoproj.io/sync-wave: "-1"`: Argo CD syncs earlier waves first and waits until they're healthy, and a Job is healthy once it completes. That's standard Argo CD behavior; the e2e test doesn't cover it.

> **Warning**: selecting a Job hands it to developers. The Job gets every allowed flag and passthrough for its container name and runs them with its own service account and Secrets. The developer, not the platform team, decides when a `Force=true` Job re-runs or gets interrupted. Don't select a Job that holds stronger credentials than the workload sharing its container name. If you must, give the Job a container name the AppConfig doesn't use.

A CronJob needs no sync option. Argo CD applies the new args to its `jobTemplate`, and the next Job it creates runs with them. A Job that's already running keeps its old args.

Flux wasn't tested. Its `kustomize.toolkit.fluxcd.io/force: Enabled` annotation should behave like `Force=true`, but check it on your cluster first.

## Read the job log

The job log is the only place a run reports anything. This log comes from running both scripts on the [sharded-server example](../examples/sharded-server/), with the stand-in registry from `test/ci-scripts`, so the digests are left out. The second line comes from `configupdater version`, so the log shows which build checked the file. A configuration that passes:

```text
render-newest: rendering registry.example.com/game/arena-config:dev-43-5b6c2d01 (sha256:...)
configupdater v0.1.1 (commit 3f9c1e27a0b4, 2026-12-21T10:00:00Z)
shard-1/app-config: written
TAG=dev-43-5b6c2d01
SEQ=43
DIGEST=sha256:...
publish-oci: pushed registry.example.com/game/deploy:dev-43-85c737db
publish-oci: moved dev to registry.example.com/game/deploy:dev-43-85c737db
TAG=dev-43-85c737db
DIGEST=sha256:...
```

The revisions in both tags have 8 hex digits, like GitLab's `CI_COMMIT_SHORT_SHA` and the example's `tagPattern`. The GitHub example passes 12, `${GITHUB_SHA:0:12}`, as the GitOps revision.

A configuration the policy rejects stops at render, and nothing is published:

```text
render-newest: rendering registry.example.com/game/arena-config:dev-44-5b6c2d01 (sha256:...)
configupdater v0.1.1 (commit 3f9c1e27a0b4, 2026-12-21T10:00:00Z)
shard-1: dev/server/ARENA_ADMIN_KEY: denied by the ConfigUpdater policy
```

The lines have the same form as [`lint`](lint.md#read-the-output) and [`render`](render.md#what-render-checks) output. The developer fixes `app-config.yaml` and pushes it again; the new tag has a higher `seq`, so the next run picks it.

`render-newest.sh` exits with:

| Status | Meaning | What the job does |
|---|---|---|
| 0 | Rendered | Goes on to publish. |
| 1 | A problem with the configuration: no matching tag, two tags with the highest `seq`, an artifact without `app-config.yaml`, or lint or render problems. With `RENDER_KIND=alerts`: an artifact without `alert-rules.yaml`, a file over 64 KiB (`render-newest: registry.example.com/shop/checkout-alerts:prod-16-1f2e3d4c: alert-rules.yaml is larger than 65536 bytes`), `promtool` rejecting the developer's file or the rendered rules, or `render-alerts` problems | Fails. Nothing is published. |
| 2 | A usage, registry or I/O error, such as `render-newest: can't list the tags of registry.example.com/game/arena-config` | Fails. Retry once the registry is reachable. |

Two tags with the same highest `seq` fail every run until someone pushes a higher one:

```text
render-newest: two tags have the highest seq; publish a higher one:
dev-44-aaaaaaa
dev-44-bbbbbbb
```

`publish-oci.sh` exits with:

| Status | Meaning | Example line |
|---|---|---|
| 0 | Published, or nothing to publish | `publish-oci: registry.example.com/game/deploy:dev already holds this tree; nothing pushed` |
| 0 | `MOVING_TAG` points to a higher `seq`; it never moves back | `publish-oci: dev points to dev-43-517145a0, seq 43 is above 3; nothing pushed` |
| 0 | The checkout is behind the branch tip, as in a retried job | `publish-oci: 85c737db is behind origin/main (<tip>): not the branch tip, nothing published` |
| 1 | HEAD isn't on `PUBLISH_BRANCH`, `MOVING_TAG` moved while the job ran, `MOVING_TAG` points to a digest no immutable tag names, or the immutable tag holds another tree | `publish-oci: HEAD isn't on PUBLISH_BRANCH main; ...` |
| 2 | A usage, Git, registry or I/O error | |

`propose-mr.sh` exits with:

| Status | Meaning | Example line |
|---|---|---|
| 0 | Proposed | `propose-mr: proposed config(api-prod): prod-7-5b6c2d01 on configupdater/api-prod` |
| 0 | Nothing to propose: the branch tip, or the proposal branch, already holds this tree | `propose-mr: configupdater-alerts/api-prod already holds this tree; nothing pushed` |
| 0 | The proposal branch holds a higher `seq` | `propose-mr: configupdater-alerts/api-prod proposes seq 14, above 13: newer tag already proposed; nothing pushed` |
| 0 | The checkout is behind the branch tip, as in a retried job | `propose-mr: HEAD is behind origin/main (<tip>): not the branch tip, nothing proposed` |
| 1 | HEAD isn't on `PUBLISH_BRANCH` | `propose-mr: HEAD isn't on PUBLISH_BRANCH main; run this job in a branch pipeline (or fetch more history)` |
| 1 | A change outside the files the renderer writes, listed on the next lines | `propose-mr: refusing to propose changes outside the files the renderer writes:` |
| 1 | `AUTO_MERGE=1`, but the project may merge without a passing pipeline | See [auto-merge](#let-alert-merge-requests-merge-automatically). |
| 2 | A usage, Git or API error, such as `AUTO_MERGE=1` with kind `config` | `propose-mr: AUTO_MERGE is for alerts only; a person merges every config merge request` |
| 2 | Git answered `HTTP Basic: Access denied` to the push: the bot's token expired, was revoked or lacks `write_repository` | `propose-mr: can't push configupdater-alerts/api-prod` |
| 2 | The GitLab API answered 401 or 403: `GITOPS_API_TOKEN` expired or lacks `read_api` | `propose-mr: can't read the settings of project 42 from the GitLab API` |

GitLab project access tokens expire. Give each one a rotation date in your calendar, ahead of its expiry, and turn on pipeline failure notifications for the user who owns the schedule: a failing scheduled pipeline notifies only that user.

One AppConfig with a huge `seq` pins the environment: nothing with a lower `seq` publishes until someone deletes the tags with that `seq`. For the OCI flavor that's the tags in both repositories; for the merge request flavor, the tag in the configuration repository and the `configupdater/<name>` branch.

## Check a GitOps checkout on merge requests

On a merge request against the GitOps repository, you can check that the committed `app-config/` directories still match the configuration. Pull the AppConfig tag the merge request title names from `CONFIG_REPO`, with the pull-only credential, then run `render --check` without `--source` and `--digest`:

```sh
configupdater render --check --config configupdater/dev.yaml --gitops . app-config.yaml
```

It exits 0 when every directory matches. When one doesn't, it prints the directory and exits 1:

```text
shard-1/app-config: out of date
```

This proves that the patches match the `app-config.yaml` you pass, so it catches a hand edit in `app-config/`. It doesn't prove that the digest in the header belongs to that file: anyone who can write to the GitOps repository can edit the header, and `--check` never fetches the artifact. It doesn't check a flag schema either. [Render](render.md#keep-a-checkout-up-to-date-in-ci) lists every reason a directory can be out of date.

## Render alert rules in GitLab CI

v0.2.0 ships GitLab jobs that render a developer's alert rules with [`render-alerts`](alerts.md) and propose them in a merge request of their own. With `AUTO_MERGE=1`, GitLab merges that merge request once its pipeline passes. Configuration merge requests always wait for a person. [Decision 0005](decisions/0005-alert-merge-requests-merge-automatically.md) records the trade-off. There's no GitHub example yet.

### How the alert jobs work

The application pipeline checks and publishes `alert-rules.yaml`, and four jobs in the GitOps project take it from there:

1. **`alert-rules-check`** and **`publish-alert-rules`** (application pipeline): `alert-rules-check` runs `promtool check rules --lint-fatal alert-rules.yaml` from a `prom/prometheus` image pinned by digest, in merge requests and before publishing. `publish-alert-rules` needs it, and pushes `alert-rules.yaml` to `ALERTS_REPO` as `<ENV_PREFIX>-<pipeline IID>-<short SHA>`, with artifact type `application/vnd.ngdmquannn.configupdater.alertrules.v1+yaml`. It runs on protected branches when the file changes. The optional `trigger-render` job then starts the GitOps pipeline.
2. **`configupdater-alerts-prod-render`** (GitOps pipeline, pull access only, only when `ALERTS_REPO` is set) runs `render-newest.sh` with `RENDER_KIND=alerts`. It picks the tag with the highest `seq`, refuses a file over 64 KiB, runs `promtool check rules --lint-fatal` on the developer's file, then `render-alerts`, then `promtool` on the rendered rules.
3. **`configupdater-alerts-prod`** (environment `configupdater-alerts-prod`, the alerts bot's token, only when `ALERTS_REPO` is set) runs `propose-mr.sh alerts`. It commits only `**/app-alerts/kustomization.yaml` and `**/app-alerts/prometheusrule.yaml`, runs the checks of `alerts-mr-check` on that commit, and pushes `configupdater-alerts/<name>` with the title `alerts(<name>): <tag>`.
4. **`alerts-mr-check`** runs in the pipeline of each merge request from `configupdater-alerts/<name>`. [`check-alerts-mr.sh`](../examples/ci/check-alerts-mr.sh) reads `spec.alerts.path`, `rule.name` and `rule.namespace` from the ConfigUpdater file as committed at the merge request's diff base, never from the merge request. It allows changes only to the two files in that `<path>/app-alerts/`, each starting with the header `render-alerts` writes: the fixed `kustomization.yaml` and one PrometheusRule document with that name and namespace.
5. **`alerts-bot-check`** runs in every merge request pipeline. [`check-bot-mr.sh`](../examples/ci/check-bot-mr.sh) fails a pipeline the alerts bot started from any branch but `configupdater-alerts/<name>` for a name in `ALERTS_CU_FILES`, so the bot's merge requests can't skip `alerts-mr-check`.

Both check jobs read their scripts from the merge request's diff base, never from the merge request. The jobs that run `oras` in `gitlab-ci.yml` extend `.oras`, which sets `entrypoint: [""]`: the oras image's entrypoint is `/bin/oras`, and the runner needs to start its shell. The jobs are in [`gitlab-render.yml`](../examples/ci/gitlab-render.yml) and [`gitlab-ci.yml`](../examples/ci/gitlab-ci.yml). Add a render and a propose job for each environment whose ConfigUpdater sets `spec.alerts`, and its name to `ALERTS_CU_FILES`.

### Set the CI/CD variables

Mark every variable protected and every credential masked. In the application project, next to the variables of the lint jobs:

| Variable | Value |
|---|---|
| `ALERTS_REPO` | OCI repository for the rule file, separate from `CONFIG_REPO`, with tag immutability on: `registry.example.com/shop/checkout-alerts` |
| `ALERTS_REGISTRY_USER`, `ALERTS_REGISTRY_PASSWORD` | Push access to `ALERTS_REPO` only |

In the GitOps project:

| Variable | Environment scope | Value |
|---|---|---|
| `ALERTS_REPO` | All | The same repository |
| `CONFIG_PULL_USER`, `CONFIG_PULL_PASSWORD` | All | Pull access to `CONFIG_REPO` and `ALERTS_REPO` only |
| `PROMTOOL_URL` | All | The `linux-amd64` Prometheus release archive of the version your cluster runs, such as `https://github.com/prometheus/prometheus/releases/download/v3.17.0/prometheus-3.17.0.linux-amd64.tar.gz` |
| `PROMTOOL_SHA256` | All | Its line in the release's `sha256sums.txt`; for 3.17.0, `9a73a05033c76ccec9dba2285eabdd897d347186908fa79417356f915fdb9427` |
| `GITOPS_ALERTS_PUSH_TOKEN` | `configupdater-alerts-prod` | The alerts bot: a project access token on the GitOps project, role Developer, scope `write_repository`. Not the config bot's `GITOPS_PUSH_TOKEN`. |
| `GITOPS_API_TOKEN` | `configupdater-alerts-prod` | Only with `AUTO_MERGE=1`: a token with scope `read_api` on the GitOps project. `propose-mr.sh` reads the project's merge settings with it. |

The examples assume amd64 runners: `ORAS_URL` and `PROMTOOL_URL` point at `linux-amd64` archives, and `CONFIGUPDATER_URL` should too. On arm64 runners, swap each archive URL for its `arm64` build and its SHA-256 with it.

The render job has no environment, so it sees only the variables scoped to all environments: the pull credential, never a token. Set these in the CI file itself, as the example does:

- **`ALERTS_BOT_USER`**: the user name of the alerts bot, the one GitLab shows for its project access token
- **`ALERTS_CU_FILES`**: `<metadata.name>=<ConfigUpdater file>` for each ConfigUpdater with `spec.alerts`, separated by spaces, such as `shop-api-prod=configupdater/prod.yaml`
- **`ENV_PREFIX`, `CU_FILE`, `PUBLISH_BRANCH`, `CU_NAME`**: per job, as for the configuration jobs; the propose job also needs `CU_FILE`
- **`AUTO_MERGE`**: `"1"` on the propose job to merge automatically; unset or `"0"` leaves the merge to a person
- **`AUTO_MERGE_OPTION`**: the push option to send, `merge_request.merge_when_pipeline_succeeds` by default; newer GitLab versions also accept `merge_request.auto_merge`

"Minimum role to use pipeline variables" set to "No one allowed", from [GitLab settings](#gitlab-settings), keeps a trigger or a schedule from overriding `AUTO_MERGE` or any of these.

### Let alert merge requests merge automatically

`AUTO_MERGE=1` is safe only with all of these, which need GitLab Premium or Ultimate. On GitLab Free, leave `AUTO_MERGE` unset: a person merges each alert merge request, and the checks still run.

- **Merge checks**: in **Settings > Merge requests**, turn **Pipelines must succeed** on and **Skipped pipelines are considered successful** off. `propose-mr.sh` reads both through the API and pushes nothing otherwise.
- **Bot-only branches**: protect `configupdater-alerts/*` with **Allowed to merge** set to **No one**, **Allowed to push and merge** set to the alerts bot, and **Allowed to force push** on.
- **Merge rights**: on `PUBLISH_BRANCH`, **Allowed to merge** lists your maintainers and the alerts bot. The config bot never gets merge rights.
- **CI file in another project**: in **Settings > CI/CD > General pipelines**, point **CI/CD configuration file** at a file in a project only the platform team can change, such as `.gitlab-ci.yml@platform/gitops-ci`. A merge request branch then can't drop `alerts-mr-check` or `alerts-bot-check` from its own pipeline.
- **Review for everything else** (recommended): CODEOWNERS approval for every path outside `**/app-alerts/`, or a GitOps repository that holds only alert output.
- **Narrow AppProject** (recommended): the Argo CD AppProject that syncs `app-alerts/` allows only `monitoring.coreos.com/PrometheusRule` in the rule namespace.

Whoever holds the alerts bot's token can open a merge request that changes any path and merge it, once its pipeline passes. The CI file in another project, CODEOWNERS and the AppProject limit what that person can reach. Both push options should wait for the merge request pipeline; check the one you use on your GitLab before you rely on it.

### Roll it out in order

The check jobs read their scripts from the target branch, so the scripts land first:

1. Copy `render-newest.sh`, `publish-oci.sh`, `propose-mr.sh`, `check-alerts-mr.sh` and `check-bot-mr.sh` into `ci/` of the GitOps repository, and merge them into `PUBLISH_BRANCH` through a reviewed merge request. Add the jobs only after that: `alerts-bot-check` runs in every merge request pipeline and fails while its script is missing from the target branch.
2. Add `spec.alerts` to each ConfigUpdater file and merge it the same way. `alerts-mr-check` reads it from the diff base.
3. Create the alerts bot, its token and the variables, the `configupdater-alerts-prod` protected environment and the branch protection above.
4. Add the alert jobs to the CI file, with `AUTO_MERGE` unset, and point the project at it.
5. Add `publish-alert-rules` to the application pipeline and push `alert-rules.yaml`. After the first pipeline, set the `process_mode` of the new resource group, as in [Run one job per environment at a time](#run-one-job-per-environment-at-a-time).
6. Read a few alert merge requests, merge them yourself, then set `AUTO_MERGE: "1"`.

### Read the alert job logs

The render job of a rule file that passes, run with the stand-in registry from `test/ci-scripts` and promtool 3.17.0. The `configupdater version` line is left out, and `<tmp>` is the job's temporary directory:

```text
render-newest: rendering registry.example.com/shop/checkout-alerts:prod-12-5b6c2d01 (sha256:...)
Checking <tmp>/pull/alert-rules.yaml
  SUCCESS: 3 rules found

prod/app-alerts: written
Checking /tmp/configupdater-rules.yaml
  SUCCESS: 3 rules found

TAG=prod-12-5b6c2d01
SEQ=12
DIGEST=sha256:...
```

A PromQL syntax error stops at the first `promtool`, before `render-alerts` runs:

```text
Checking <tmp>/pull/alert-rules.yaml
  FAILED:
<tmp>/pull/alert-rules.yaml: 13:15: group "api-alerts", rule 1, "ApiErrorRateHigh": could not parse expression: 1:82: parse error: unexpected end of input
render-newest: promtool rejects registry.example.com/shop/checkout-alerts:prod-15-1f2e3d4c
```

A policy problem stops at `render-alerts`, in the form [Run render-alerts](alerts.md#run-render-alerts) shows:

```text
<tmp>/pull/alert-rules.yaml: prod/api-alerts/ApiErrorRateHigh: label cluster is set by the platform
```

Both exit 1 and propose nothing; the developer fixes the file and pushes a higher `seq`. The propose job ends with one line, such as `propose-mr: proposed alerts(api-prod): prod-12-5b6c2d01 on configupdater-alerts/api-prod`. Its other lines and exit codes are in [Read the job log](#read-the-job-log). With `AUTO_MERGE=1` and the merge checks off, it fails with:

```text
propose-mr: AUTO_MERGE needs "Pipelines must succeed" on and "Skipped pipelines are considered successful" off in project 42; nothing pushed
```

In the merge request pipeline, the check jobs print:

```text
check-bot-mr: the alerts bot proposes configupdater-alerts/api-prod for configupdater/prod.yaml
check-alerts-mr: 84227e1c59090c3beb6d2e0b5c3695694fb24037..3ea448cb943a4b6e7f20a5d5481e156b97c9f900 changes only prod/app-alerts
```

A commit that someone added to the branch fails `alerts-mr-check`:

```text
check-alerts-mr: not a change render-alerts makes for configupdater/prod.yaml: prod/kustomization.yaml
```

A hand edit inside `app-alerts/`, such as another `metadata.namespace`, fails with `check-alerts-mr: prod/app-alerts/prometheusrule.yaml isn't what render-alerts writes`. A bot merge request from another branch fails `alerts-bot-check` with `check-bot-mr: the alerts bot may only open merge requests from configupdater-alerts/<name> for a <name> in ALERTS_CU_FILES, not from feature/x`. Both scripts exit 0 when the check passes, 1 when it fails and 2 on a usage or Git error.

## Upgrade from v0.1.x

Nothing in the CLI breaks. v0.2.0 adds `render-alerts`, `spec.alerts` and the `Job` and `CronJob` workload kinds; v0.1.x had no container image, so there's nothing to migrate there. A GitLab setup copied from the v0.1.1 examples needs these changes when it takes the new `gitlab-render.yml`:

1. Merge `ci/propose-mr.sh` into `PUBLISH_BRANCH` before the new jobs run, and `ci/check-alerts-mr.sh` and `ci/check-bot-mr.sh` too if you add the alert jobs.
2. Expect two jobs for each merge request environment: `configupdater-prod-render`, then `configupdater-prod`. The render job has no environment.
3. Scope `REGISTRY_HOST`, `CONFIG_PULL_USER`, `CONFIG_PULL_PASSWORD`, `CONFIG_REPO`, `CONFIGUPDATER_URL` and `CONFIGUPDATER_SHA256` to all environments, so the render job sees them. Keep `GITOPS_PUSH_TOKEN` scoped to `configupdater-prod`.
4. Merge the new `workflow:` rules into your own, so `configupdater/*` and `configupdater-alerts/*` get merge request pipelines only.

## What render in CI lacks next to the controller

The CI job applies the same validation and policy as the controller will, but v0.2.0 doesn't have:

- **A flag schema check against the deployed image**: render doesn't check one. `lint --schema` in the application pipeline is the only compatibility check; see [Lint](lint.md#check-against-a-flag-schema).
- **Status, Events or metrics**: a failed run shows up only in the CI job log.
- **A watch loop**: the job wakes on a schedule or a trigger. Without a trigger, a change can wait up to one schedule interval.
- **`Direct` write-back**: the job never commits to a branch. It opens a merge request or publishes an artifact.

The OCI flavor also gives up two goals of the proposal: Git no longer records what's deployed, and the change deploys without a merge request. Keep registry audit logs and CI job logs as long as you keep Git history. The two scripts are examples, not a supported interface, and go away when the controller ships. Track that work in the [v0.3.0 milestone](https://github.com/ngdmquannn/configupdater/milestone/1).

## How it's tested

[`hack/e2e/kind.sh`](../hack/e2e/kind.sh) runs both scripts against Argo CD on a local kind cluster with a plain-HTTP registry. It publishes `test/e2e/gitops` as an OCI artifact and syncs it with an Application like the one above. The tree holds a Deployment, a Job with `Force=true` and a CronJob, all running container `app`. After each case, it checks the workloads the case changed:

- **`publish`** and **`update`**: v1, then v2, roll out, and the published tree has no `.git` and passes `render --check`
- **`denied`**: a flag the policy denies makes `render-newest.sh` exit 1 and leaves the checkout as it was; no tag changes, and after a hard refresh the pods keep their arguments
- **`unchanged`**: a second run pushes nothing
- **`ordering`**: seqs 9, 10 and a late 3 render 10, and a job that rendered 3 doesn't move `dev`
- **`tie`**: two tags with seq 11 are rejected, and seq 12 rolls forward
- **`job`**: an AppConfig that changes the args makes Argo CD re-create the Job under a new uid, and its log shows the new args; a sync operation without a change keeps the same Job
- **`cronjob`**: the CronJob's template gets the new args, and a Job started from it with `kubectl create job --from` logs them

After cleanup, the run fails unless every object it created is gone and every other Application, AppProject and namespace name is as it was before setup.

Run it from the repository root with `hack/e2e/kind.sh run`; [CONTRIBUTING](../CONTRIBUTING.md#running-the-e2e-test) lists what the cluster needs. The kind node has no `git`, so the e2e test runs `publish-oci.sh` with `PUBLISH_WITHOUT_GIT=1`. Git mode is covered by `test/ci-scripts/run.sh`, which `hack/verify.sh scripts` runs without a cluster. The merge request flavor has no end-to-end test yet.
