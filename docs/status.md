# Project status

This page is the handoff point between work sessions. Update it in the same commit as the work it describes.

## Current phase

[v0.1.0](https://github.com/ngdmquannn/configupdater/milestone/2) is render in CI, with no controller. A CI job runs `lint` and `render`, then publishes the GitOps tree as an OCI artifact or a merge request. Argo CD syncs the result. [Decision 0002](decisions/0002-render-in-ci.md) explains the trade-offs. The work is on `main`, ready to tag as v0.1.0.

## Done for v0.1.0

These have merged into `main`:

- **Lint**: `configupdater lint` checks an `app-config.yaml` in the application pipeline ([lint.md](lint.md)).
- **Render**: `configupdater render` writes the `app-config/` Component into a GitOps checkout ([render.md](render.md)).
- **Render check**: `render --check` reads the header of the existing Component, so it runs without `--source` and `--digest`.
- **CI scripts**: `examples/ci/render-newest.sh` picks the newest AppConfig by `seq`, and `examples/ci/publish-oci.sh` publishes the tree. Its default git mode publishes only from the tip of the GitOps branch.
- **Example CI jobs**: `examples/ci/gitlab-render.yml` and `examples/ci/github-render.yml` run both scripts.
- **End-to-end test**: `hack/e2e/kind.sh` passes all six cases (`publish`, `update`, `denied`, `unchanged`, `ordering`, `tie`) against Argo CD 3.6.3 on Kubernetes 1.35. It covers the OCI target only.
- **Decision 0002**: [ship render in CI before the controller](decisions/0002-render-in-ci.md).
- **Architecture page**: [architecture.md](architecture.md), which `hack/verify.sh architecture` keeps in step with the packages.
- **CI and security scanning**: tests, golangci-lint, CodeQL, govulncheck, dependency review, gitleaks and Scorecard. The release workflow builds archives with SBOMs, SHA-256 checksums and a cosign signature.
- **CI guide**: [ci.md](ci.md) sets up the render job, points Argo CD at the artifact and reads the job log.

## Next

1. Release v0.1.0 and check the signed checksums. The Release run for the `v0.1.0` tag failed before it published anything: the syft download left an archive in the checkout. The fix is on `develop`, with a CI job that rehearses the release on every pull request. A tag runs the workflow from its own commit, so the fix has to reach `main` and `release` first, then `v0.1.0` is tagged again on the new release commit.
2. Ship [v0.1.x](https://github.com/ngdmquannn/configupdater/milestone/3) patches to `render`:
   - [#9](https://github.com/ngdmquannn/configupdater/issues/9): Jobs and CronJobs, `configKey` and a typed flag schema, each needing a decision record
   - [#5](https://github.com/ngdmquannn/configupdater/issues/5): a schema check on rendered manifests
3. Build the controller in [v0.2.0](https://github.com/ngdmquannn/configupdater/milestone/1): the registry client, `Direct` write-back, the container image, `install.yaml` and install docs. It replaces the CI scripts.

After that, [v0.3.0](https://github.com/ngdmquannn/configupdater/milestone/4) adds merge requests from the controller, the Helm chart and integration docs. [Later](https://github.com/ngdmquannn/configupdater/milestone/5) holds what bigger adopters need: configuration files mounted into the pod ([#3](https://github.com/ngdmquannn/configupdater/issues/3)) and structural changes such as a new shard ([#4](https://github.com/ngdmquannn/configupdater/issues/4)).

## Open questions

These came out of review and still need a decision or an edit:

- Merge request state: the no-reopen rule and `status.pullRequest.url` need to read merge requests, which a `write_repository` token can't do. Require `read_api`, or drop the rule. Needed for v0.3.0.
- The shape of credential Secrets (registry and Git) isn't specified. Needed for v0.2.0.
- Which `pullRequest.provider` applies when `protectedBranches` forces `PullRequest` on a ConfigUpdater that says `Direct`. Needed for v0.3.0.
- The kind end-to-end test runs only against a local cluster. Running it in GitHub Actions needs a new action, which counts as a new dependency.
- The merge request flavor of the CI job has no end-to-end test; that needs Gitea or GitLab in the cluster, so it fits with v0.3.0.
