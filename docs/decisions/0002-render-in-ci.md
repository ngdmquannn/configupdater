# 0002: Ship render in CI before the controller

- Status: accepted
- Date: 2026-12-14

## Context

A team wants to turn on `ARENA_CHEATS: "on"` in dev without filing a ticket. The [proposal](../proposals/0001-configupdater.md) delivers that through a controller, which needs a registry client, Git write-back and an install in the cluster. None of those exist yet. `configupdater lint` and `configupdater render` do: render already applies every validation rule and policy check, and writes the `app-config/` Component into a GitOps checkout.

The proposal turned down two ways to get there without a controller. Alternative 2, CI committing to the GitOps repository, gives every application pipeline write access to it. Alternative 3 lists Argo CD OCI sources, which take the deployed version out of Git. Both costs are real. Still, a team that runs `render` in a CI job gets the same validation and policy checks today.

## Decision

v0.1.0 ships the CLI for use in CI, with no controller. A CI job renders the Component and publishes the result to one of two supported targets:

- **Merge request**: the job force-pushes the fixed branch `configupdater/<name>` and opens or updates a merge request against the target branch.
- **OCI artifact**: the job pushes the whole rendered GitOps tree, without `.git`, as an OCI artifact. An Argo CD Application with an `oci://` `repoURL`, a `path` naming the overlay and a moving `targetRevision` syncs it.

The job can run in either of two pipelines:

- **The GitOps repository's pipeline**, recommended when a platform team owns deployment. The ConfigUpdater file, its policy and the publish credentials stay out of application pipelines. That answers the concern in Alternative 2. The application pipeline wakes the job with an optional trigger; otherwise a schedule runs it.
- **The application pipeline**, simpler when one team owns both repositories. The trade-off: anyone who can edit that pipeline can publish the deploy tree, because the job holds the publish credentials.

Both placements run the same job. It lists the AppConfig tags matching `^<env>-[0-9]{1,18}-[0-9a-f]{7,40}$`, picks the highest `seq` numerically, and pulls that tag by digest. Two tags with the same `seq` fail the job with exit status 1. It runs `lint`, then `render --source "$CONFIG_REPO:<tag>" --digest <AppConfig manifest digest>`, so the Component header records what the controller will record.

A run that changes nothing publishes nothing. The OCI flavor pulls the moving tag (`MOVING_TAG`, default `<env>`) into an empty directory and compares it with `diff -r`. Only when the trees differ does it push an immutable tag, `<env>-<seq>-<gitops revision>`, and move `MOVING_TAG` to it. Comparing artifact digests doesn't work, because pushing the same tree twice gives two different digests. The merge request flavor pushes only when `git diff --quiet origin/configupdater/<name>` fails.

The commit message and the merge request title are `config(<name>): <tag>`. The description lists digests, the GitOps commit and the changed directories. It never includes flag values or text a developer wrote, so reviewers open the diff to see values.

Proposal Alternatives 2 and 3 (Argo CD OCI sources) are now supported as an interim path, with their costs kept.

## Consequences

Compared with the controller, v0.1.0 lacks:

- the flag schema check against the deployed image; `lint --schema` in the application pipeline is the only compatibility check
- status conditions, Events and metrics; a failed run shows up only in the CI job log
- a watch loop; the job wakes on a schedule or a trigger, so a change can wait up to one schedule interval
- `Direct` write-back to a branch
- guardrails a CR can't override; the CI platform's protected branches or environments scope the credentials instead

The OCI target also gives up a Goal of the proposal: Git no longer records what is deployed. The artifact tags and the Component header do.

Every decision in the AGENTS.md drift list still holds:

- **Images**: the job reads the AppConfig and renders arguments and env; it never changes an image reference.
- **Write-back target**: `render` writes only `<dir>/app-config/` as a Kustomize Component. The OCI artifact carries that tree unchanged. Helm values stay planned for `v1beta1` and Docker Compose stays out of scope.
- **Deny-by-default**: `render` applies the same validation rules and policy. On any problem it exits 1 and the job publishes nothing.
- **Ordering**: the job picks the tag by numeric `seq`, never by timestamp or push order.
- **Protected branches and merge request text**: the merge request flavor only opens merge requests from `configupdater/<name>`, with generated text. The OCI flavor writes to no branch.
- **Naming**: unchanged.

The job ships as two example scripts, `examples/ci/render-newest.sh` and `examples/ci/publish-oci.sh`, not as a supported interface. They go away when v0.2.0 ships the registry client and the controller takes over tag selection. Moving to the controller costs at most one header rewrite, because the header values are the same. Until then, every adopter carries a CI job and the credentials it needs.
