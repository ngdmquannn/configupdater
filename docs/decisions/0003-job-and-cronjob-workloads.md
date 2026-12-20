# 0003: Select Job and CronJob workloads

- Status: accepted
- Date: 2026-12-20

## Context

`targets[].workloads[].kind` accepts `Deployment`, `StatefulSet`, `DaemonSet` and `Rollout`. A team that runs a database migration as a Job, or a nightly report as a CronJob, can't give it the flags its server gets. For example, the `migrate` Job runs container `app` with `args: [--v=2]`, and the team wants `--log-format=json` from `app-config.yaml` there too. Today `configupdater lint` rejects that ConfigUpdater with `kind must be one of Deployment, StatefulSet, DaemonSet, Rollout`.

Jobs and CronJobs differ from the existing kinds in two ways:

- **Where the containers are**: a Job keeps them at `spec.template.spec.containers`, like a Deployment. A CronJob keeps them at `spec.jobTemplate.spec.template.spec.containers`.
- **How a change reaches the cluster**: a Job's pod template is immutable, so new arguments need a new Job. A CronJob's template isn't, but it only shapes the Jobs it creates later.

Tested with Argo CD 3.6.3 on Kubernetes 1.35, with automated sync, self-heal and Argo CD's default client-side apply, the GitOps engine handles a changed Job like this. `ServerSideApply=true` wasn't tested; it's expected to fail loudly with `field is immutable` too.

- **Plain Job**: the sync fails with `spec.template: ... field is immutable`. The application still reports Healthy.
- **`Force=true`**: Argo CD deletes and re-creates the Job, which runs with the new arguments. A sync without a change doesn't re-run it.
- **`Replace=true`**: always fails. With `Force=true,Replace=true`, the Job re-runs on every sync.
- **Hook Job**: hooks aren't diffed. A change that touches only the hook Job leaves the application Synced while the Job keeps its old arguments.
- **`ttlSecondsAfterFinished`**: self-heal re-creates the Job each time the TTL deletes it.
- **CronJob**: syncs without any option. Only Jobs it creates after the change get the new arguments.

## Decision

`kind` also accepts `Job` and `CronJob`. Like the existing kinds, they're case-sensitive and take no API group, so `job` and `batch/Job` are rejected.

Workload matching uses kind and name only, not the API group. A custom resource named `Job` in another group is matched too, and fails with `no container named` unless it keeps containers at the same path; [#39](https://github.com/ngdmquannn/configupdater/issues/39) adds the group.

Each kind maps to one containers path in `internal/manifest`. Reading the base manifest, the `test` and `add` operations in each patch, and render's verify step all use that path. A kind with no path is an error, never a guess. Init and ephemeral containers are never patched, so an initContainer with the selected container's name is ignored.

ConfigUpdater still only appends `args` and `env` in `<dir>/app-config/`. It adds no annotation, sync option or field to the base manifest. The GitOps engine decides whether a Job re-runs after a change. In Argo CD, the platform team sets `argocd.argoproj.io/sync-options: Force=true` on each Job it selects and leaves out `ttlSecondsAfterFinished`.

`render` prints no warning about how a selected Job will sync, and the docs describe the traps instead. A warning has these problems:

- **Engine-specific**: it would describe Argo CD only, since the Flux behavior is unverified.
- **Wrong audience**: it would describe the base manifest, which the platform team owns, in every developer's CI log on every run.
- **No way to silence it**: an intentional hook Job would warn forever, and a suppression setting needs its own decision.
- **New output contract**: `render` has no warning channel today.

The plain-Job failure is already visible as a sync error in Argo CD. The command planned in [#5](https://github.com/ngdmquannn/configupdater/issues/5), which checks rendered manifests, is the place to revisit warnings.

## Consequences

- **Re-runs**: with `Force=true`, any AppConfig change that reaches a selected Job re-runs it. A new flag value re-runs a migration Job, and a forced re-create is expected to stop a Job that's still running (untested). The platform team opts in per Job by selecting it.
- **Privilege**: a selected Job gets every allowed flag and passthrough for its container name and runs them with its own credentials. The developer, not the platform team, decides when a `Force=true` Job re-runs or is interrupted. Don't select a Job that holds stronger credentials than the workload sharing its container name, or give the Job a container name the AppConfig doesn't use.
- **Shared keys**: configuration stays keyed by container name. A Deployment and a Job that both run container `app` get the same `workloads.app` flags until `configKey` exists.
- **Name clashes**: a Deployment and a Job with the same name in one directory would write the same patch file. `render` reports a `duplicate` problem instead of overwriting one with the other.
- **Traps stay in the docs**: a Job selected without `Force=true` makes every sync fail until someone adds the option. A hook Job, `Replace=true` or a TTL each misbehave in their own way, and only the docs warn about them.
- **CronJob timing**: a change affects the next scheduled Job, not one already running.
- **Flux unverified**: Flux's `kustomize.toolkit.fluxcd.io/force: Enabled` should behave like `Force=true`, but nobody has tested it.
