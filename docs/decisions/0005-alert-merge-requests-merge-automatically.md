# 0005: Let alert merge requests merge automatically

- Status: accepted
- Date: 2026-12-20

## Context

Developers change their alert rules several times a week ([decision 0004](0004-alert-rules-per-environment.md)). If a person must merge each alert merge request, every threshold change waits for a platform engineer, and the rules fall behind the code they watch.

Two settled points stand in the way. AGENTS.md drift item 5 says protected branches only receive merge requests and merge request text never includes developer-written text. [Decision 0002](0002-render-in-ci.md) keeps the drift list whole for the merge request flavor "because a person merges every change". The maintainer decided that alert merge requests merge automatically once their checks pass. Configuration merge requests keep their human merge: a flag change restarts pods, and CI has no flag schema check against the deployed image.

## Decision

Alert changes still arrive as merge requests, titled `alerts(<name>): <tag>`, from the branch `configupdater-alerts/<name>`. With `AUTO_MERGE=1`, the push that creates or updates the merge request adds a GitLab push option, so GitLab merges it once its pipeline passes. The option is `merge_request.merge_when_pipeline_succeeds` by default. Newer GitLab versions also accept `merge_request.auto_merge`; `AUTO_MERGE_OPTION` picks the one to send.

The merge request title and description hold generated text only: the source reference, the artifact digest, the GitOps commit and the changed directories. They never include rule names, expressions, labels or annotations, which the developer wrote.

Four gates stand between a developer's file and the merge:

1. **Render and promtool**: `promtool check rules --lint-fatal` runs on the developer's file, then `render-alerts` runs its checks, then `promtool` runs again on the rendered rules. All of it runs in the protected-branch pipeline of the GitOps repository, before any push.
2. **Path allowlist on push**: `propose-mr.sh` refuses to propose a diff that changes anything outside `**/app-alerts/kustomization.yaml` and `**/app-alerts/prometheusrule.yaml`.
3. **Path check on the merge request**: an `alerts-mr-check` job in the merge request pipeline allows changes only in this ConfigUpdater's `<alerts.path>/app-alerts/`, and only a `kustomization.yaml` with the fixed content `resources: [prometheusrule.yaml]`.
4. **Project settings**: "Pipelines must succeed" is on and "Skipped pipelines are considered successful" is off. `propose-mr.sh` reads both through the GitLab API and refuses `AUTO_MERGE=1` otherwise, so it needs a token that can read the project's settings.

Configuration merge requests never merge automatically. `propose-mr.sh` exits with status 2 when `AUTO_MERGE=1` is set for kind `config`.

`AUTO_MERGE=1` is only safe with these preconditions, which the docs state:

- **Bot-only branches**: only the bot can push to `configupdater-alerts/*`. This needs branch protection that names a user, which GitLab Free lacks; on GitLab Free, leave `AUTO_MERGE` unset.
- **Merge permission**: the bot may merge into the target branch.
- **CI file outside the repository**: the GitOps project's CI configuration path points at a file in a separate project, so a pushed branch can't change the pipeline that checks it.
- **Narrow AppProject** (recommended): the Argo CD AppProject that syncs `app-alerts/` allows only `monitoring.coreos.com/PrometheusRule` in the rule namespace.
- **Review for everything else** (recommended): CODEOWNERS approval for every path outside `**/app-alerts/`, or a separate GitOps repository that holds only alert output.

## Consequences

- **Leaked bot token**: whoever holds the bot's token can open a merge request that changes any path on the target branch and merge it. Gates 1 and 2 run in the bot's own job, so they don't stop a person with the token. Gates 3 and 4 do, but only while the CI file lives in a separate project. CODEOWNERS approval outside `**/app-alerts/`, or a GitOps repository that holds only alert output, limits the damage to alert rules. The recommended AppProject limits what Argo CD applies from `app-alerts/`.
- **Noisy rules deploy unreviewed**: a valid rule that pages too often reaches the cluster without a person reading it. The fix is a roll-forward: the developer changes the rule file and a new merge request follows.
- **Unverified push option**: both push options are expected to wait for the merge request pipeline. Check the one you use on your GitLab before you rely on it.
- **A second token scope**: the settings check needs API read access, which the push-only bot token of [decision 0002](0002-render-in-ci.md) doesn't have.
- **GitLab only**: v0.2.0 ships the GitLab jobs. A GitHub example comes later.
- **Decision 0002**: "a person merges every change" no longer holds for alert merge requests with `AUTO_MERGE=1`. It still holds for configuration merge requests.
- **Drift list**: item 5 in AGENTS.md now reads "Protected branches only receive merge requests, and merge request text never includes developer-written text; alert merge requests may merge automatically (decision 0005)".

## Alternatives

- **A person merges every alert merge request**: the current rule. Every threshold change waits for a platform engineer, which is the delay this decision removes.
- **Push alert changes straight to the target branch**: it skips the merge request pipeline and breaks drift item 5 for protected branches.
- **Auto-merge configuration too**: a flag change restarts pods, and without the controller nothing checks the flags against the deployed image.
