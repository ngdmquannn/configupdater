# AGENTS.md

Instructions for coding agents (and humans) working in this repository. Read this before changing anything.

## Project

ConfigUpdater is a Kubernetes controller, in the design phase, that delivers application-owned runtime configuration (flags, arguments, environment variables) from an OCI artifact to a GitOps repository, after checking it against a flag schema attached to the running image. There is no code yet.

The source of truth for behavior is [docs/proposals/0001-configupdater.md](docs/proposals/0001-configupdater.md). If a change alters behavior or the API, update the proposal first, then the docs and examples that describe it.

## Layout

- `README.md`: short landing page; links out instead of repeating docs
- `docs/problem.md`, `docs/concepts.md`, `docs/faq.md`: explanation pages for users
- `docs/proposals/`: design proposals (KEP style)
- `docs/diagrams/*.d2`: diagram sources; `docs/assets/*.svg` are generated from them
- `examples/`: complete AppConfig and ConfigUpdater files, CI jobs, and a GitOps fixture that must keep building
- `hack/verify.sh`: every check the repository relies on
- `drafts/`: local scratch space, ignored by Git

## Decisions that must not drift

These were settled in the proposal. Don't change them as a side effect of other work:

- ConfigUpdater never updates images; it reads the image that's running
- Write-back targets Kustomize Components in `<dir>/app-config/`; Helm values are planned for `v1beta1`; Docker Compose is out of scope
- Names are deny-by-default; nothing in the base manifest can be overridden; `$(` is rejected in values and only `passthrough` emits references
- Artifact ordering uses the numeric `seq` in the tag, never client-supplied timestamps
- Protected branches only receive merge requests, and merge request text never includes developer-written text
- The display name is "ConfigUpdater"; commands, namespaces, image names and the API group are lowercase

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
- Keep everything generic: placeholders are `registry.example.com` and `git.example.com`; never mention a specific company, product or game engine

## Diagrams

Edit the `.d2` source, then run `docs/diagrams/render.sh` and commit the source and both SVGs together. The README embeds them with a `<picture>` element so GitHub picks the light or dark variant.

## Before you commit

1. Run `hack/verify.sh` and fix anything it reports.
2. Review changed prose with the `writing-guidelines` skill.
3. Make small commits, one logical change each, with a [Conventional Commits](https://www.conventionalcommits.org/) subject (`docs(faq): answer the Helm question`) and a sign-off (`git commit -s`).
4. Don't add AI attribution trailers, and don't push without the maintainer's go-ahead.
