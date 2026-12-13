# Examples

These files follow the API in the [proposal](../docs/proposals/0001-configupdater.md). There's no controller to run them against yet, but the GitOps fixture builds with `kubectl` today, so you can see what the controller would commit.

The directory contains:

| Path | What it shows |
|---|---|
| [`sharded-server/`](sharded-server/) | A server deployed once per shard that reads its variables from repeated `--var NAME=value` arguments. Uses `argTemplate`, secret passthrough and direct commits to a dev branch. |
| [`sharded-server/gitops/`](sharded-server/gitops/) | The GitOps repository after ConfigUpdater has written `shard-1/app-config/`. Build it with `kubectl kustomize examples/sharded-server/gitops/shard-1`; regenerate it with [`configupdater render`](../docs/render.md). |
| [`go-service/`](go-service/) | Two Go services using the standard `flag` package, with production changes going through merge requests and `schemaCheck: Enforce`. |
| [`ci/gitlab-ci.yml`](ci/gitlab-ci.yml) | CI jobs that publish `app-config.yaml`, attach a flag schema to the image and lint the configuration against it. See [Lint app-config.yaml in CI](../docs/lint.md). |
| [`install/git-credentials.yaml`](install/git-credentials.yaml) | A Git credential Secret scoped to one repository and a set of branches. |

Hostnames such as `registry.example.com` and `git.example.com` are placeholders.
