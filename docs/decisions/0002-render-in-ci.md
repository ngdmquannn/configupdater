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

- **The GitOps repository's pipeline**: recommended when a platform team owns deployment. The ConfigUpdater file, its policy and the publish credentials stay out of application pipelines. That answers the concern in Alternative 2. The application pipeline wakes the job with an optional trigger; otherwise a schedule runs it.
- **The application pipeline**: simpler when one team owns both repositories. The trade-off: anyone who can edit that pipeline can publish the deploy tree, because the job holds the publish credentials.

Both placements run the same job. It lists the AppConfig tags matching `^<env>-[0-9]{1,18}-[0-9a-f]{7,40}$`, picks the highest `seq` numerically, and pulls that tag by digest. If two tags share the highest `seq`, the job fails with exit status 1. A tie below the highest `seq` doesn't matter: failing on it would block the environment until someone deleted a tag. It runs `lint`, then `render --source "$CONFIG_REPO:<tag>" --digest <AppConfig manifest digest>`, so the Component header records what the controller will record. `render` doesn't verify the header; it records what the job claims.

A run that changes nothing publishes nothing. The OCI flavor pulls the moving tag (`MOVING_TAG`, usually `<env>`) into an empty directory and compares it with `diff -r`. Only when the trees differ does it push an immutable tag, `<MOVING_TAG>-<seq>-<gitops revision>`, and move `MOVING_TAG` to it. Comparing artifact digests doesn't work, because pushing the same tree twice can give two different digests. The merge request flavor pushes only when `git diff --quiet origin/configupdater/<name>` fails.

Jobs MUST be serialized per environment. A job MUST NOT move `MOVING_TAG` to a `seq` below the one it points to. The example `publish-oci.sh` enforces this. It publishes only when HEAD, detached or not, is the tip of the GitOps branch. A retried job for an older commit, an ancestor of the tip, publishes nothing and exits 0. Any other HEAD, such as a merge request's merge commit, exits 1. It also exits 1 when `MOVING_TAG` moves while it runs, or points to a digest that no immutable tag names. It ships the files Git tracks, as committed, plus the files `render` writes: `**/app-config/kustomization.yaml` and `**/app-config/[!.]*.patch.yaml`. No other untracked file ships, so `.netrc`, other dotfiles and stray YAML stay out. Keep deploy-tree artifacts in their own repository. Every tag except `MOVING_TAG` is immutable, and only the publish job's credential can push.

The commit message and the merge request title are `config(<name>): <tag>`. The description lists digests, the GitOps commit and the changed directories. It never includes flag values or text a developer wrote, so reviewers open the diff to see values. It also drops the per-workload diff and the schema check result that the proposal's [Pull request mode](../proposals/0001-configupdater.md#pull-request-mode) lists.

Alternative 2, in merge request form, and the Argo CD OCI entry of Alternative 3 are now interim paths, with their costs kept.

## Consequences

Compared with the controller, v0.1.0 lacks:

- the flag schema check against the deployed image; `lint --schema` in the application pipeline is the only compatibility check
- status conditions, Events and metrics; a failed run shows up only in the CI job log
- a watch loop; the job wakes on a schedule or a trigger, and without a trigger, a change can wait up to one schedule interval
- `Direct` write-back to a branch
- guardrails a CR can't override, in either placement; the CI platform's protected branches or environments scope the credentials instead

The job needs pull on the configuration repository, plus push on the publish repository or a Developer token with `write_repository` on the GitOps repository.

The OCI target also gives up two Goals of the proposal: Git no longer records what is deployed, and protected environments get no pull request. The artifact holds the tip of the GitOps branch plus the rendered `app-config/` files, and no commit holds those files. The OCI target deploys without a merge request. Don't use it for an environment whose GitOps branch is protected; use the merge request flavor.

What records a deployment instead is weaker than Git. `render` doesn't verify the header; it records what the job claims. Registry tags carry no author or review and can be deleted. Keep registry audit logs and CI job logs as long as Git history.

The AGENTS.md drift list holds in full for the merge request flavor, because a person merges every change. For the OCI target it holds only as far as the publish credential is contained. Anyone holding the OCI push credential can publish any manifest, such as a new image, a privileged pod or an edited base. That skips `render` entirely, and Argo CD syncs it. Item by item:

- **Images**: the job never changes an image reference, but the credential can publish one.
- **Write-back target**: `render` writes only `<dir>/app-config/` as a Kustomize Component, and the artifact carries that tree. Helm values stay planned for `v1beta1` and Docker Compose stays out of scope.
- **Deny-by-default and the base manifest**: `render` applies the same validation rules and policy, and on any problem the job publishes nothing. A direct push with the credential bypasses both.
- **Ordering**: the job picks the tag by numeric `seq`, never by timestamp or push order.
- **Protected branches and merge request text**: the merge request flavor only opens merge requests from `configupdater/<name>`, with generated text. The OCI target deploys without a merge request, as described above. The proposal's [Pull request mode](../proposals/0001-configupdater.md#pull-request-mode) says `configupdater/*` SHOULD be protected; GitLab Free can't limit it to the bot, and the GitHub example's `GITHUB_TOKEN` can't be its only writer (see [docs/ci.md](../ci.md#github-settings)).
- **Naming**: unchanged.

In the application-pipeline placement, the people the policy limits also edit the policy and hold the credential. Deny-by-default, base protection and "never updates images" become advisory there. In the GitOps-repository placement they hold only if the publish credential exists in that job alone.

The job ships as two example scripts, `examples/ci/render-newest.sh` and `examples/ci/publish-oci.sh`, not as a supported interface. They go away when v0.2.0 ships the registry client and the controller takes over tag selection. If the controller records different header values, moving to it costs one header rewrite. Until then, every adopter carries a CI job and the credentials it needs.
