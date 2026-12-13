# Project status

This page is the handoff point between work sessions. Update it in the same commit as the work it describes.

## Current phase

Design. The proposal, docs and examples are written; there's no code yet, and the repository hasn't been published.

## Next

1. Publish the repository, turn on private vulnerability reporting and Discussions.
2. Milestone 1: `configupdater lint`, which parses `app-config.yaml`, applies the validation rules and checks names against a flag schema.

Later milestones, in order: the renderer and `configupdater render`, the registry client, the controller with `Direct` write-back, GitLab merge requests, packaging (image, Helm chart, `install.yaml`), end-to-end tests.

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
