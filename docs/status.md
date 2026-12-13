# Project status

This page is the handoff point between work sessions. Update it in the same commit as the work it describes.

## Current phase

Building v0.1.0. The proposal, docs and examples are written, `configupdater lint` is written, and `configupdater render` renders the Component offline on `feat/renderer`. CI runs tests, golangci-lint, gosec, govulncheck and gitleaks.

## Next

1. Review and merge `feat/lint-cli` into `develop`. It adds a release workflow (goreleaser, SHA-256 checksums, cosign signatures) that runs on a `vX.Y.Z` tag on the `release` branch; no tag has been pushed.
2. Review and merge `feat/renderer`, which builds on `feat/lint-cli`.
3. Milestone 3, the end-to-end demo: the registry client, the controller with `Direct` write-back, and a script that runs it on kind with a local registry, Gitea and Argo CD.

Later milestones, in order: GitLab merge requests, packaging (image, Helm chart, `install.yaml`), end-to-end tests.

## Open questions

These came out of review and still need a decision or an edit:

- Merge request state: the no-reopen rule and `status.pullRequest.url` need to read merge requests, which a `write_repository` token can't do. Require `read_api`, or drop the rule.
- The shape of credential Secrets (registry and Git) isn't specified.
- Which `pullRequest.provider` applies when `protectedBranches` forces `PullRequest` on a ConfigUpdater that says `Direct`.

## Gaps for v0.2.0

An adopter running a sharded stateful service needs more than `v1alpha1` covers. Each gap has an issue in the [v0.2.0 milestone](https://github.com/ngdmquannn/configupdater/milestone/1):

- [#3](https://github.com/ngdmquannn/configupdater/issues/3): configuration files mounted into the pod
- [#4](https://github.com/ngdmquannn/configupdater/issues/4): structural changes such as a new shard or unit
- [#5](https://github.com/ngdmquannn/configupdater/issues/5): a schema check on rendered manifests, which can ship before the controller
