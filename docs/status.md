# Project status

This page is the handoff point between work sessions. Update it in the same commit as the work it describes.

## Current phase

[v0.1.1](https://github.com/ngdmquannn/configupdater/releases/tag/v0.1.1) is the latest release (2026-12-20). ConfigUpdater is render in CI, with no controller. A CI job runs `lint` and `render`, then publishes the GitOps tree as an OCI artifact or a merge request. Argo CD syncs the result. [Decision 0002](decisions/0002-render-in-ci.md) explains the trade-offs. The release has archives for Linux and macOS on amd64 and arm64, each with an SBOM. Its `checksums.txt` is signed keyless with cosign, and the checks in [Verify a release download](lint.md#verify-a-release-download) pass on it. The current milestone is [v0.2.0](https://github.com/ngdmquannn/configupdater/milestone/6), alert rules in CI. It also ships the Jobs and CronJobs planned for v0.1.2, which gets no tag of its own.

## Shipped in v0.1.0

These shipped in the v0.1.0 release:

- **Lint**: `configupdater lint` checks an `app-config.yaml` in the application pipeline ([lint.md](lint.md)).
- **Render**: `configupdater render` writes the `app-config/` Component into a GitOps checkout ([render.md](render.md)).
- **Render check**: `render --check` reads the header of the existing Component, so it runs without `--source` and `--digest`.
- **CI scripts**: `examples/ci/render-newest.sh` picks the newest AppConfig by `seq`, and `examples/ci/publish-oci.sh` publishes the tree. Its default git mode publishes only from the tip of the GitOps branch.
- **Example CI jobs**: `examples/ci/gitlab-render.yml` and `examples/ci/github-render.yml` run both scripts.
- **End-to-end test**: `hack/e2e/kind.sh` passes all six cases (`publish`, `update`, `denied`, `unchanged`, `ordering`, `tie`) against Argo CD 3.6.3 on Kubernetes 1.35. It covers the OCI target only.
- **Decision 0002**: [ship render in CI before the controller](decisions/0002-render-in-ci.md).
- **Architecture page**: [architecture.md](architecture.md), which `hack/verify.sh architecture` keeps in step with the packages.
- **CI and security scanning**: tests, golangci-lint, CodeQL, govulncheck, dependency review, gitleaks and Scorecard.
- **CI guide**: [ci.md](ci.md) sets up the render job, points Argo CD at the artifact and reads the job log.
- **Release dry run**: a CI job runs the release steps on every pull request, with goreleaser in snapshot mode. It fails if a step leaves a file in the checkout. A file the syft download left in the checkout broke the first `v0.1.0` tag run, which published nothing. [#30](https://github.com/ngdmquannn/configupdater/pull/30) fixed it and added this job, now a required check on `main` and `release`.

## Shipped in v0.1.1

These shipped in the [v0.1.1](https://github.com/ngdmquannn/configupdater/releases/tag/v0.1.1) release on 2026-12-20:

- **Version command**: `configupdater version` and `--version` print the version, commit and commit date of the build ([#33](https://github.com/ngdmquannn/configupdater/issues/33), [lint.md](lint.md#check-the-installed-version)). `render-newest.sh` and the lint CI example print it in the job log.
- **Release changelog**: comes from `git log`, so it needs no token. It leaves out merge, docs, chore, test, ci and style commits and groups the rest into security fixes, features, bug fixes and other changes ([#33](https://github.com/ngdmquannn/configupdater/issues/33)).
- **Release dry run**: also runs `goreleaser check`, checks the line the snapshot binary prints, and renders and checks the changelog.

## Done for v0.2.0

These ship in v0.2.0. Alert rules, their CI jobs and the scans come from pull requests [#42](https://github.com/ngdmquannn/configupdater/pull/42), [#43](https://github.com/ngdmquannn/configupdater/pull/43) and [#44](https://github.com/ngdmquannn/configupdater/pull/44), which merge before these docs:

- **Jobs and CronJobs**: `targets[].workloads[].kind` accepts `Job` and `CronJob` ([#9](https://github.com/ngdmquannn/configupdater/issues/9), [decision 0003](decisions/0003-job-and-cronjob-workloads.md)). [render.md](render.md#select-jobs-and-cronjobs) shows the selection, and [ci.md](ci.md#run-jobs-and-cronjobs-with-argo-cd) lists what each Argo CD sync option does to a changed Job. Only Argo CD 3.6.3 was tested; Flux is unverified.
- **End-to-end test**: `hack/e2e/kind.sh` now passes eight cases, adding `job` and `cronjob`. The Job and CronJob run `public.ecr.aws/docker/library/redis:8.10.1-alpine` with `imagePullPolicy: Never`, so the image must already be on the node. The script never pulls it; [CONTRIBUTING](../CONTRIBUTING.md#running-the-e2e-test) has the load command.
- **Alert rules**: `configupdater render-alerts` renders a developer's Prometheus rule file into one PrometheusRule per environment, scoped to its namespace, from the new `spec.alerts` ([decision 0004](decisions/0004-alert-rules-per-environment.md), [alerts.md](alerts.md)). `examples/alerts` holds a rule file, the ConfigUpdaters for dev and prod and the rendered output; CI checks it with `promtool` 3.17.0.
- **Alert jobs for GitLab CI**: `render-newest.sh` takes `RENDER_KIND=alerts`; `propose-mr.sh`, `check-alerts-mr.sh` and `check-bot-mr.sh` propose and check alert merge requests, which may merge automatically with `AUTO_MERGE=1` ([decision 0005](decisions/0005-alert-merge-requests-merge-automatically.md), [ci.md](ci.md#render-alert-rules-in-gitlab-ci)). The configuration merge request job now renders and proposes in two jobs.
- **CLI image**: each release from v0.2.0 pushes a multi-arch `ghcr.io/ngdmquannn/configupdater` image with an SBOM attestation and a keyless cosign signature ([lint.md](lint.md#use-the-container-image)). It's built from pinned Alpine packages on an empty base. The tag run is the first real push and signature.
- **Security scanning**: Trivy, Grype and Opengrep scan every pull request, every day and each release dry run; the release scans the tagged commit again before it builds ([CONTRIBUTING](../CONTRIBUTING.md#security-scans)).

The alert flow has no end-to-end test: the kind cluster has no PrometheusRule CRD, and the GitLab jobs run only in `test/ci-scripts` against a stand-in registry and a local Git remote. Check the auto-merge push option on your GitLab before you rely on it.

## Next

1. Release v0.2.0 once #42, #43, #44 and these docs are on `develop`.
2. Ship [v0.1.x](https://github.com/ngdmquannn/configupdater/milestone/3) patches:
   - [#9](https://github.com/ngdmquannn/configupdater/issues/9): `configKey`, a problem for AppConfig keys no target selects, and a typed flag schema checked by `render --schema`, each needing a decision record
   - [#5](https://github.com/ngdmquannn/configupdater/issues/5): a command that checks rendered manifests against the flag schema; decision 0003 names it as the place to revisit warnings about how a selected Job will sync
3. Build the controller in [v0.3.0](https://github.com/ngdmquannn/configupdater/milestone/1): the registry client, `Direct` write-back, `install.yaml` and install docs. It replaces the CI scripts and reuses `internal/alertrules`.

After that, [v0.4.0](https://github.com/ngdmquannn/configupdater/milestone/4) adds merge requests from the controller, the Helm chart and integration docs. [Later](https://github.com/ngdmquannn/configupdater/milestone/5) holds what bigger adopters need: configuration files mounted into the pod ([#3](https://github.com/ngdmquannn/configupdater/issues/3)) and structural changes such as a new shard ([#4](https://github.com/ngdmquannn/configupdater/issues/4)).

## Open questions

These came out of review and still need a decision or an edit:

- Merge request state: the no-reopen rule and `status.pullRequest.url` need to read merge requests, which a `write_repository` token can't do. Require `read_api`, or drop the rule. Needed for v0.4.0.
- The shape of credential Secrets (registry and Git) isn't specified. Needed for v0.3.0.
- Which `pullRequest.provider` applies when `protectedBranches` forces `PullRequest` on a ConfigUpdater that says `Direct`. Needed for v0.4.0.
- The kind end-to-end test runs only against a local cluster. Running it in GitHub Actions needs a new action, which counts as a new dependency.
- The merge request flavor of the CI job has no end-to-end test; that needs Gitea or GitLab in the cluster, so it fits with v0.4.0.
- Decision 0004, decision 0005 and the proposal describe the alert CI flow differently from the jobs that shipped: promtool from a release archive instead of the image, in the render job instead of a job of its own, and a separate alerts bot. The text needs an edit before the release.
