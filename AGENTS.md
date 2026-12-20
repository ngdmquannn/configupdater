# AGENTS.md

Instructions for coding agents (and humans) working in this repository. Read this before changing anything.

## Project

ConfigUpdater is a Kubernetes controller, under development, that delivers application-owned runtime configuration (flags, arguments, environment variables) from an OCI artifact to a GitOps repository, after checking it against a flag schema attached to the image that repository deploys. The `configupdater lint` command exists; the controller doesn't yet.

The source of truth for behavior is [docs/proposals/0001-configupdater.md](docs/proposals/0001-configupdater.md). [docs/status.md](docs/status.md) says what's in progress and what's next; read it at the start of every session and update it when you finish.

## Layout

- `README.md`: short landing page; links out instead of repeating docs
- `docs/problem.md`, `docs/concepts.md`, `docs/faq.md`: explanation pages for users
- `docs/lint.md`, `docs/render.md`, `docs/alerts.md`, `docs/ci.md`: how-to pages for the CLI and the CI job
- `docs/architecture.md`: the packages, the lint and render flows and CI, with a diagram
- `docs/proposals/`: design proposals (KEP style)
- `docs/decisions/`: decision records for changes to the proposal
- `docs/status.md`: current phase, next steps, open questions
- `docs/diagrams/*.d2`: diagram sources; `docs/assets/*.svg` are generated from them
- `cmd/configupdater/`: the CLI entry point and its subcommands; `api/v1alpha1/`: the ConfigUpdater types; `internal/`: packages shared by the CLI and, later, the controller
- `examples/`: complete AppConfig and ConfigUpdater files, CI jobs, and a GitOps fixture that must keep building
- `test/e2e/`: the GitOps fixture and Argo CD templates that `hack/e2e/kind.sh` runs on a local kind cluster (see CONTRIBUTING.md)
- `hack/verify.sh`: every check the repository relies on (`hack/` is the Kubernetes convention for developer scripts)
- `.githooks/`: pre-commit and commit-msg hooks; `.github/workflows/`: CI
- `drafts/`: local scratch space, ignored by Git

## Before you change something, read

| If you touch | Read first |
|---|---|
| Behavior, API fields, defaults | The matching section of the proposal and docs/decisions/ |
| Validation, policy, credentials, merge requests | The proposal's Security model and Validation rules |
| `examples/` | The proposal's API section; the fixture must still build |
| Docs or README | The Writing section below |
| Diagrams | The Diagrams section below |
| New package, flow or external system | docs/architecture.md and its diagram |

## Decisions that must not drift

These were settled in the proposal. Don't change them as a side effect of other work; changing one needs a decision record (see Workflow):

- ConfigUpdater never updates images; it reads the image the GitOps repository deploys
- Write-back targets Kustomize Components in `<dir>/app-config/` and, for alert rules, a Kustomization in `<alerts.path>/app-alerts/` (decision 0004); Helm values are planned for `v1beta1`; Docker Compose is out of scope
- Names are deny-by-default; nothing in the base manifest can be overridden; `$(` is rejected in values and only `passthrough` emits references
- Artifact ordering uses the numeric `seq` in the tag, never client-supplied timestamps
- Protected branches only receive merge requests, and merge request text never includes developer-written text; alert merge requests may merge automatically (decision 0005)
- The display name is "ConfigUpdater"; commands, namespaces, image names and the API group are lowercase

## Workflow

Work moves through these roles. One person or agent can hold several, but a reviewer is never the author of the change it reviews:

1. **Plan**: break the issue into small tasks, each with the files it touches, the test that proves it and the proposal section it implements. The maintainer approves the plan.
2. **Implement**: one task at a time, test first, in its own branch or worktree.
3. **Verify**: `hack/verify.sh` and the tests pass.
4. **Review**: a fresh reviewer checks the change against the proposal and the decisions above. Changes to validation, policy, credentials, CI or merge request handling also get a security review. Prose gets a writing review.
5. **Record**: if a decision changed, add a record in docs/decisions/ and update the proposal in the same commit. Update docs/status.md.
6. **Merge**: through a pull request into `develop`, once the reviews pass and CI is green. [Merging, pushing and asking first](#merging-pushing-and-asking-first) says who merges.

## Branches and releases

- `develop` is where work lands. Feature branches open pull requests against it.
- `main` only changes through a pull request from `develop`. Nobody pushes to it directly.
- A release merges `main` into `release`, and the release commit on `release` gets a `vX.Y.Z` tag.

## Merging, pushing and asking first

- **Merge**: an agent the maintainer runs, never the change's author, merges a pull request into `develop` once its reviews pass and CI is green
- **Push**: agents commit in their own branch or worktree and don't push; feature branches are pushed, and pull requests opened, from the maintainer's session
- **Ask first**: any change to `main` or `release`, tagging or publishing a release, changing CI permissions, adding a dependency
- **Never**: push to `main`, rewrite history that has been pushed, commit secrets or anything from `drafts/`, add AI attribution trailers

## Writing

All prose follows the `writing-guidelines` skill (Vercel). The rules that matter most here:

- Address the reader as "you", use active voice and contractions, keep sentences under about 20 words
- Each page does one job and opens with a short summary paragraph
- Sentence case for headings; headings say what the section contains
- Introduce lists with a colon; `- **Term**: description` for definition lists
- One paragraph per line in Markdown source; don't hard-wrap
- No em dashes, no `simple`, `easy`, `just`, `very`, `really`, no rhetorical questions, no emoji, no marketing adjectives
- No centered taglines, badge walls or logos in the README; at most the two existing badges
- Show a concrete example (a flag name, an error message, a diff) instead of describing a benefit
- Keep everything generic: placeholders are `registry.example.com` and `git.example.com`; never name an employer, an internal system or a game engine (naming the tools ConfigUpdater works with, such as Argo CD or GitLab, is fine)
- The proposal keeps the KEP style (Title Case headings, neutral reference voice); the voice rules above apply to the other pages

## Diagrams

Edit the `.d2` source, then run `docs/diagrams/render.sh` and commit the source and both SVGs together. The README embeds them with a `<picture>` element so GitHub picks the light or dark variant.

## Before you commit

1. Enable the hooks once per clone: `git config core.hooksPath .githooks`. They run `hack/verify.sh`, check the commit message and note commits over 300 lines.
2. Review changed prose with the `writing-guidelines` skill.
3. Make small commits, one logical change each, with a [Conventional Commits](https://www.conventionalcommits.org/) subject (`docs(faq): answer the Helm question`) and a sign-off (`git commit -s`). Keep commits under about 300 changed lines so a reviewer can read each one in one sitting. `hack/commit-size-recommend.sh` prints a note past that but never blocks; `go.sum` and generated SVGs don't count.
