# Examples

| Path | What it shows |
|---|---|
| [`sharded-server/`](sharded-server/) | A server deployed once per shard that reads its variables from repeated `--var NAME=value` arguments. Shows `argTemplate`, secret passthrough and direct commits to a dev branch. |
| [`sharded-server/gitops/`](sharded-server/gitops/) | What the GitOps repository looks like after configupdater has written `shard-1/app-config/`. Build it with `kubectl kustomize examples/sharded-server/gitops/shard-1`. |
| [`go-service/`](go-service/) | Two Go services using the standard `flag` package, production changes through merge requests, `Enforce` schema checks. |
| [`ci/gitlab-ci.yml`](ci/gitlab-ci.yml) | CI jobs that publish `app-config.yaml`, attach a flag schema to the image and lint the configuration against it. |
| [`install/git-credentials.yaml`](install/git-credentials.yaml) | A Git credential Secret scoped to one repository and a set of branches. |

All hostnames are placeholders.
