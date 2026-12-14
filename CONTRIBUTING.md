# Contributing

The project is in the design phase, so the most useful thing you can do now is read the [proposal](docs/proposals/0001-configupdater.md). Open an issue when something doesn't fit your setup, such as a use case it misses or a flag convention `argTemplate` can't express. Report security problems through [SECURITY.md](SECURITY.md) instead.

## Pull requests

For anything larger than a typo, open an issue before you send a pull request. Then follow these rules:

- Open the pull request against `develop`, not `main`. `main` only changes through pull requests from `develop`.
- Keep each pull request to one change, and aim for commits of 300 changed lines or fewer. A reviewer can read that much closely in one sitting, and a small commit is easier to revert or find with `git bisect`. Google's guide to [small changes](https://google.github.io/eng-practices/review/developer/small-cls.html) explains the reasoning. The pre-commit hook and CI print a note for larger commits; they never block one.
- Use [Conventional Commits](https://www.conventionalcommits.org/) for commit subjects, for example `docs(proposal): clarify passthrough`.
- Sign off your commits (`git commit -s`) to certify the [Developer Certificate of Origin](https://developercertificate.org/).
- Run `git config core.hooksPath .githooks` once after cloning. The hooks run `hack/verify.sh` and check your commit messages, the same checks CI runs.
- Install the tools `hack/verify.sh` uses so the hooks can run every check: Go, [golangci-lint](https://golangci-lint.run/), [gitleaks](https://github.com/gitleaks/gitleaks), PyYAML, `kubectl` or `kustomize`, and `d2`. A check whose tool is missing is skipped locally; CI runs the ones that matter for each change.

## Running CI on GitLab

GitHub Actions in `.github/` is the canonical pipeline and the only one that publishes releases. If you mirror the repository to GitLab, `.gitlab/ci.yml` runs the same checks there, plus GitLab's SAST and secret detection. Set **Settings > CI/CD > General pipelines > CI/CD configuration file** to `.gitlab/ci.yml`.

## License for contributions

By contributing, you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
