# Render in CI and publish to Argo CD

v0.1.0 has no controller, so you run ConfigUpdater from a CI job instead. The job picks the newest `app-config.yaml` from your registry, runs `configupdater lint` and `configupdater render`, and publishes the result: as an OCI artifact that Argo CD syncs, or as a merge request against your GitOps repository. This page shows how to set up that job, point Argo CD at the artifact, read the job log, run Kubernetes Jobs and CronJobs under Argo CD, and render alert rules in GitLab CI. [Decision 0002](decisions/0002-render-in-ci.md) records why v0.1.0 works this way and what it gives up.

## How the job works

Every run does the same four steps:

1. [`render-newest.sh`](../examples/ci/render-newest.sh) lists the AppConfig tags that match `^<env>-[0-9]{1,18}-[0-9a-f]{7,40}$` and picks the highest `seq`, compared as a number. A tag pushed late by a slow pipeline never wins over a higher `seq`. It doesn't read `spec.source.tagPattern`.
2. It pulls that tag by digest and runs `configupdater lint`, then `configupdater render --source "$CONFIG_REPO:<tag>" --digest <digest>`. Render applies the policy and every [check](render.md#what-render-checks), and writes `app-config/` into the checkout.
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
- **GitOps repository**: copy both scripts into it as `ci/render-newest.sh` and `ci/publish-oci.sh`. Keep each ConfigUpdater file outside every overlay, such as `configupdater/dev.yaml`.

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
- **GitHub**: `concurrency: {group: configupdater-dev, cancel-in-progress: false}`. A new run waits and replaces any run already waiting, which is fine because it renders the newest tag anyway.

### Fetch the whole history

In git mode, the default, `publish-oci.sh` publishes only when the checkout is the tip of `PUBLISH_BRANCH`. A retried job for an older commit publishes nothing and exits 0. To tell an older commit of the branch from a commit off it, it needs the branch history, so set `GIT_DEPTH: "0"` in GitLab or `fetch-depth: 0` in `actions/checkout`. With a shallow clone, a job can fail with:

```text
publish-oci: HEAD isn't on PUBLISH_BRANCH main; run this job in a branch pipeline (or fetch more history)
```

The same line appears when the job runs on a merge request's merge commit or on another branch. The example jobs never run in merge request pipelines.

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
| 1 | A problem with the configuration: no matching tag, two tags with the highest `seq`, an artifact without `app-config.yaml`, or lint or render problems | Fails. Nothing is published. |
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

## What v0.1.0 lacks next to the controller

The CI job applies the same validation and policy as the controller will, but v0.1.0 doesn't have:

- **A flag schema check against the deployed image**: render doesn't check one. `lint --schema` in the application pipeline is the only compatibility check; see [Lint](lint.md#check-against-a-flag-schema).
- **Status, Events or metrics**: a failed run shows up only in the CI job log.
- **A watch loop**: the job wakes on a schedule or a trigger. Without a trigger, a change can wait up to one schedule interval.
- **`Direct` write-back**: the job never commits to a branch. It opens a merge request or publishes an artifact.

The OCI flavor also gives up two goals of the proposal: Git no longer records what's deployed, and the change deploys without a merge request. Keep registry audit logs and CI job logs as long as you keep Git history. The two scripts are examples, not a supported interface, and go away when the controller ships. Track that work in the [v0.2.0 milestone](https://github.com/ngdmquannn/configupdater/milestone/1).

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
