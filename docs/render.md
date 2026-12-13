# Render app-config.yaml into a GitOps checkout

`configupdater render` does on your laptop what the controller will do in the cluster. It reads an `app-config.yaml` and a `ConfigUpdater`, applies every check, and writes the `app-config/` Kustomize Component into each target directory of a GitOps checkout. Use it to try ConfigUpdater before the controller exists, or to see exactly what the controller would commit.

## Try it on the example

You need Go 1.26 or later and `kubectl`. From a clone of this repository:

```sh
go build -o configupdater ./cmd/configupdater
./configupdater render \
  --config examples/sharded-server/configupdater.yaml \
  --gitops examples/sharded-server/gitops \
  examples/sharded-server/app-config.yaml
kubectl kustomize examples/sharded-server/gitops/shard-1
```

The command prints `shard-1/app-config: written`. The built Deployment now ends its arguments with the developer's variables, after the platform team's own:

```text
- --server-key
- $(SERVER_KEY)
- --var
- ARENA_CHEATS=on
- --var
- ARENA_ENV=dev
```

Change a value in `app-config.yaml`, for example `ARENA_LOADTEST: "on"`, and run `render` again to see the patch change. Run `git checkout examples/` afterwards to put the example back.

## What render checks

Before writing anything, `render` applies:

- the rules from [`configupdater lint`](lint.md)
- the `policy` in the ConfigUpdater: a name must match an allow glob and no deny glob
- the render settings: with `render.as: Env`, flags must be valid env names and passthrough isn't allowed
- the base manifest: a flag already in the base arguments, in any dash spelling, an env name already in the base container, and an env name the container references as `$(NAME)` are all rejected

If any check fails, `render` prints the problems in the same form as `lint`, exits with status 1 and writes nothing. Problems found in a target directory start with the directory instead of the file name:

```text
shard-1: dev/shard-1/ARENA_ENV: flag is already set in the base arguments
```

## Keep a checkout up to date in CI

`--check` compares instead of writing. It lists every directory whose `app-config/` differs from what `render` would write and exits with status 1 if there is one:

```sh
configupdater render --check --config configupdater.yaml --gitops . app-config.yaml
```

This repository's tests run `--check` on the example, so the committed fixture always matches the code.

## Options

| Option | Meaning |
|---|---|
| `--config FILE` | The ConfigUpdater. Its `environment` selects the overrides. |
| `--gitops DIR` | The GitOps checkout. Target paths are relative to it. |
| `--source REF`, `--digest SHA` | Recorded in the header of `kustomization.yaml`, as the controller records the artifact. |
| `--check` | Report out of date directories instead of writing. |

`render` builds each target in memory with Kustomize. It refuses remote resources, symlinks and paths outside the checkout, and it replaces the existing `app-config/` with an empty Component while building, so the checks see the base manifest only.
