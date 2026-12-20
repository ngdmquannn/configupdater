# Render app-config.yaml into a GitOps checkout

`configupdater render` does on your laptop what the controller will do in the cluster. It reads an `app-config.yaml` and a `ConfigUpdater`, applies every check, and writes the `app-config/` Kustomize Component into each target directory of a GitOps checkout. Use it to try ConfigUpdater before the controller exists, or to see what the controller would commit.

## Try it on the example

You need Go 1.27 or later and `kubectl`. From a clone of this repository:

```sh
go build -o bin/configupdater ./cmd/configupdater
./bin/configupdater render \
  --config examples/sharded-server/configupdater.yaml \
  --gitops examples/sharded-server/gitops \
  examples/sharded-server/app-config.yaml
kubectl kustomize examples/sharded-server/gitops/shard-1
```

The command prints `shard-1/app-config: written`. Because you didn't pass `--source` or `--digest`, it also rewrites the header of `shard-1/app-config/kustomization.yaml`. When you're done, run `git checkout examples/` to restore the example.

The built Deployment now lists the developer's variables after the platform team's arguments. The first two:

```text
- --server-key
- $(SERVER_KEY)
- --var
- ARENA_CHEATS=on
- --var
- ARENA_ENV=dev
```

Change a value in `app-config.yaml`, for example `ARENA_LOADTEST: "on"`, and run `render` again to see the patch change.

## What render checks

Before writing anything, `render` applies:

- the rules from [`configupdater lint`](lint.md)
- the selection: every key under `workloads` in `app-config.yaml` must name a container that a workload in the ConfigUpdater selects. An entry that nothing selects would never reach a pod, so `render` reports `defaults/worker: no workload in the ConfigUpdater selects this container`.
- the `policy` in the ConfigUpdater: a flag or env name must match an allow glob and no deny glob, and a passthrough name must match `allowPassthrough`. Env globs ignore case, and deny globs also treat `-` and `_` alike.
- the render settings: with `render.as: Env`, flags must be valid env names and passthrough isn't allowed; a value can't start with `-` when `argTemplate` gives it its own argument
- the base manifest: a flag already in the base command or arguments is rejected. With a `--{name}` or `-{name}` template, `-name`, `--name`, `-name=value` and `-name value` all count; other templates are matched by their own shape. An env name already in the base container, or referenced there as `$(NAME)`, is rejected too.

Then it builds each target again with the new Component and checks that every container ends up with the rendered arguments. This catches an overlay that doesn't list `components: [app-config]`.

If any check fails, `render` prints the problems in the same form as `lint`, exits with status 1 and writes nothing. Problems found in a target directory start with the directory, and name the workload when they come from the base manifest and the container when they come from the policy:

```text
shard-1: dev/shard-1/ARENA_ENV: flag is already set in the base command or arguments
shard-1: dev/server/ARENA_LOADTEST: denied by the ConfigUpdater policy
```

A directory whose containers have nothing in `app-config.yaml` gets an empty Component, so a container you remove from the file loses its old patch.

## Select Jobs and CronJobs

A workload's `kind` can also be `Job` or `CronJob`. The kind is case-sensitive and takes no group, so `job` and `batch/Job` fail. This ConfigUpdater gives a migration Job and a nightly CronJob the developer's flags:

```yaml
spec:
  targets:
    - path: dev
      workloads:
        - kind: Job
          name: migrate
          container: app
        - kind: CronJob
          nameSelector: "night*"
          container: app
```

`render` appends arguments and env to `spec.template.spec.containers` in a Job and to `spec.jobTemplate.spec.template.spec.containers` in a CronJob. It never patches `initContainers`, even one with the selected container's name. When a sidecar comes first in a CronJob, the patch targets index 1 and starts like this:

```yaml
- op: test
  path: /spec/jobTemplate/spec/template/spec/containers/1/name
  value: app
- op: add
  path: /spec/jobTemplate/spec/template/spec/containers/1/args/-
  value: --log-format=json
```

Keep these in mind:

- **Container names are shared**: the AppConfig is keyed by container name, so a Deployment and a Job that both run container `app` get the same `workloads.app` flags.
- **The developer controls the Job**: a selected Job gets every allowed flag and passthrough for its container name and runs them with its own credentials. A config change decides when a `Force=true` Job re-runs or gets interrupted. Don't select a Job that holds stronger credentials than the workload sharing its container name, or give the Job a container name the AppConfig doesn't use.
- **Names must differ by more than kind**: a Deployment and a Job both named `migrate` in one directory would share the patch file `migrate.app.patch.yaml`, so `render` reports `two workloads share a name` and writes nothing.
- **A Job's pod template is immutable**: a changed Job only reaches the cluster if your GitOps engine deletes and re-creates it. [Run Jobs and CronJobs with Argo CD](ci.md#run-jobs-and-cronjobs-with-argo-cd) shows the annotation that does this and the settings that break it. `render` doesn't warn about them.

[Decision 0003](decisions/0003-job-and-cronjob-workloads.md) records why ConfigUpdater adds nothing to the base manifest for Jobs.

## Keep a checkout up to date in CI

`--check` compares instead of writing. It lists every directory whose `app-config/` differs from what `render` would write and exits with status 1 if there is one. When every directory matches, it prints nothing and exits 0. You don't need to pass `--source` or `--digest`:

```sh
configupdater render --check --config configupdater.yaml --gitops . app-config.yaml
```

Without the two flags, `--check` reads the target directories in sorted order and takes the source and digest from the first usable header. It compares every directory against those values and the patches rendered from `app-config.yaml`. A checkout rendered on a laptop, with source `local` and an empty digest, passes too.

Without the two flags, `--check` proves the patches match the `app-config.yaml` you pass. It doesn't prove the header's digest belongs to that file: anyone who can write to the GitOps repository can edit the header, and `--check` never fetches the artifact. The namespace, name and environment always come from `--config`, never from the header.

A directory whose header can't be used, or differs from the first usable one, is out of date, and its line says why:

```text
shard-1/app-config: out of date (no header)
shard-2/app-config: out of date (malformed header)
shard-3/app-config: out of date (header names another source)
shard-5/app-config: out of date (header differs from shard-4)
```

The other reasons are `header names another ConfigUpdater`, `header names another environment` and `header has a malformed digest`. A source is usable when it's `local` with an empty digest, empty, the ConfigUpdater's `spec.source.repository`, or that repository followed by `:` or `@`. A digest is usable when it's empty or has the form `sha256:` and 64 lowercase hex digits.

A missing or malformed header makes its directory out of date and exits with status 1. A file `render` can't read is an error and exits with status 2.

To check a specific artifact instead, pass both `--source` and `--digest`. `--check` with only one of them is a usage error.

This repository's tests run `--check` on the example, so the committed fixture always matches the code.

## Options and output

| Option | Meaning |
|---|---|
| `--config FILE` | The ConfigUpdater. Its `environment` selects the overrides. |
| `--gitops DIR` | The GitOps checkout. Target paths are relative to it. |
| `--source REF`, `--digest SHA` | Recorded in the header of `kustomization.yaml`, as the controller records the artifact. Default `local` and empty. With `--check`, give both or neither; with neither, the values come from the header already in the checkout. |
| `--check` | Report out of date directories instead of writing. |

Without `--check`, each target directory gets one line: `shard-1/app-config: written` or `unchanged`. With `--check`, only a directory that differs gets a line, `out of date`, followed by the reason when the header can't be used; a checkout that matches prints nothing. A directory name with anything but printable ASCII is quoted, for example `"shard\n1/app-config": written`. The exit status is 0 when everything was written or unchanged, 1 when there were problems or `--check` found a difference, and 2 for a usage or I/O error.

`render` builds each target in memory with Kustomize. Every path in a kustomization must be a file in the checkout, so remote resources, Helm charts, symlinks and paths outside the checkout are refused. While building, it replaces the existing `app-config/` with an empty Component, so the checks see the base manifest only.
