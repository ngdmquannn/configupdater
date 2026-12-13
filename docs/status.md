# Project status

This page is the handoff point between work sessions. Update it in the same commit as the work it describes.

## Current phase

Building v0.1.0. The proposal, docs and examples are written, and `configupdater lint` is on the `feat/lint-cli` branch with tests, lint, gosec, govulncheck and gitleaks in CI.

## Next

1. Review and merge `feat/lint-cli` into `develop`. It adds a release workflow (goreleaser, SHA-256 checksums, cosign signatures) that runs on a `v*` tag; no tag has been pushed.
2. Milestone 2: the renderer and `configupdater render`.

Later milestones, in order: the registry client, the controller with `Direct` write-back, GitLab merge requests, packaging (image, Helm chart, `install.yaml`), end-to-end tests.

## Open questions

These came out of review and still need a decision or an edit:

- Merge request state: the no-reopen rule and `status.pullRequest.url` need to read merge requests, which a `write_repository` token can't do. Require `read_api`, or drop the rule.
- The shape of credential Secrets (registry and Git) isn't specified.
- Which `pullRequest.provider` applies when `protectedBranches` forces `PullRequest` on a ConfigUpdater that says `Direct`.
