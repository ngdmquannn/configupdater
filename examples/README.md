# Examples

These files follow the API in the [proposal](../docs/proposals/0001-configupdater.md). There's no controller to run them against yet, but the GitOps fixture builds with `kubectl` today, so you can see what the controller would commit.

The directory contains:

| Path | What it shows |
|---|---|
| [`sharded-server/`](sharded-server/) | A server deployed once per shard that reads its variables from repeated `--var NAME=value` arguments. Uses `argTemplate`, secret passthrough and direct commits to a dev branch. |
| [`sharded-server/gitops/`](sharded-server/gitops/) | The GitOps repository after ConfigUpdater has written `shard-1/app-config/`. Build it with `kubectl kustomize examples/sharded-server/gitops/shard-1`; regenerate it with [`configupdater render`](../docs/render.md). |
| [`alerts/`](alerts/) | A developer's Prometheus rule file and the ConfigUpdaters for dev and prod. `configupdater render-alerts` turns the file into one PrometheusRule per environment, with every expression limited to that environment's namespace. `ApiSlowerThanBaseline` sets `configupdater_skip_envs: dev,qc`, so the dev PrometheusRule leaves it out. |
| [`alerts/gitops/`](alerts/gitops/) | The GitOps repository after `render-alerts` has run for dev and prod. Build both PrometheusRules with `kubectl kustomize examples/alerts/gitops/monitoring`. |
| [`go-service/`](go-service/) | Two Go services using the standard `flag` package, with production changes going through merge requests and `schemaCheck: Enforce`. |
| [`ci/gitlab-ci.yml`](ci/gitlab-ci.yml) | CI jobs that publish `app-config.yaml`, attach a flag schema to the image and lint the configuration against it. See [Lint app-config.yaml in CI](../docs/lint.md). Its optional `trigger-render` job starts the GitOps pipeline. |
| [`ci/render-newest.sh`](ci/render-newest.sh), [`ci/publish-oci.sh`](ci/publish-oci.sh) | Scripts that render the AppConfig tag with the highest `seq` into a GitOps checkout and publish the tree as an OCI artifact. The header of each script lists its inputs and exit codes. |
| [`ci/gitlab-render.yml`](ci/gitlab-render.yml) | Jobs for the GitOps repository's pipeline: one publishes the rendered tree as an OCI artifact for Argo CD, the other opens a merge request from `configupdater/<name>`. A push, a schedule or the `trigger-render` job above starts them. |
| [`ci/github-render.yml`](ci/github-render.yml) | The same two jobs as a GitHub Actions workflow for the GitOps repository, with credentials in protected Environments. A push to `main`, a schedule or `workflow_dispatch` starts it. The application workflow can also start it with `gh workflow run` and a token limited to Actions: write. That token can start, re-run, cancel or disable workflows and delete their runs, logs and artifacts, but not push code. |
| [`install/git-credentials.yaml`](install/git-credentials.yaml) | A Git credential Secret scoped to one repository and a set of branches. |

The render jobs run in the GitOps repository's pipeline, so application pipelines never hold the ConfigUpdater file, its policy or the publish credentials. If one team owns both repositories, you can run the same scripts in the application pipeline instead. The trade-off, from [decision 0002](../docs/decisions/0002-render-in-ci.md): the job holds the publish credentials, so anyone who can edit that pipeline can publish the deploy tree. Deny-by-default, base protection and "never updates images" become advisory there.

Hostnames such as `registry.example.com` and `git.example.com` are placeholders.
