# Decision records

Each file in this directory records one decision that changes or extends the [proposal](../proposals/0001-configupdater.md). Decisions made before this log existed live in the proposal itself; AGENTS.md lists the ones that must not drift.

Write a record when a change alters the API, behavior, scope or security model. Add it in the same commit as the proposal update and the code that follows from it.

Name files `NNNN-short-title.md`, numbered in order, and use this layout:

```markdown
# NNNN: Short title

- Status: accepted | superseded by NNNN
- Date: YYYY-MM-DD

## Context

What problem or question forced a decision.

## Decision

What was decided, in one or two paragraphs.

## Consequences

What changes because of it, including what gets harder.
```

Records are never deleted. To reverse one, write a new record and mark the old one as superseded.

## Records

Add a line here for each new record; `hack/verify.sh architecture` fails when one is missing:

- [0001: Tighter validation rules](0001-tighter-validation-rules.md)
- [0002: Ship render in CI before the controller](0002-render-in-ci.md)
- [0003: Select Job and CronJob workloads](0003-job-and-cronjob-workloads.md)
- [0004: Render alert rules into a PrometheusRule per environment](0004-alert-rules-per-environment.md)
- [0005: Let alert merge requests merge automatically](0005-alert-merge-requests-merge-automatically.md)
