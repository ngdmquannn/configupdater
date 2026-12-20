# Contributing

ConfigUpdater v0.1.0 runs from a CI job, and the controller is still in development. The most useful thing you can do now is try [the CI job](docs/ci.md) on your setup or read the [proposal](docs/proposals/0001-configupdater.md). Open an issue when something doesn't fit your setup, such as a use case it misses or a flag convention `argTemplate` can't express. Report security problems through [SECURITY.md](SECURITY.md) instead.

## Pull requests

For anything larger than a typo, open an issue before you send a pull request. Then follow these rules:

- Open the pull request against `develop`, not `main`. `main` only changes through pull requests from `develop`.
- Keep each pull request to one change, and aim for commits of 300 changed lines or fewer. A reviewer can read that much closely in one sitting, and a small commit is easier to revert or find with `git bisect`. Google's guide to [small changes](https://google.github.io/eng-practices/review/developer/small-cls.html) explains the reasoning. The pre-commit hook and CI print a note for larger commits; they never block one.
- Use [Conventional Commits](https://www.conventionalcommits.org/) for commit subjects, for example `docs(proposal): clarify passthrough`.
- Sign off your commits (`git commit -s`) to certify the [Developer Certificate of Origin](https://developercertificate.org/).
- Run `git config core.hooksPath .githooks` once after cloning. The hooks run `hack/verify.sh` and check your commit messages, the same checks CI runs.
- Install the tools `hack/verify.sh` uses so the hooks can run every check: Go, [golangci-lint](https://golangci-lint.run/), [gitleaks](https://github.com/gitleaks/gitleaks), PyYAML, `kubectl` or `kustomize`, [promtool](https://prometheus.io/docs/prometheus/latest/command-line/promtool/), [ShellCheck](https://www.shellcheck.net/) and `d2`. A check whose tool is missing is skipped locally; CI runs the ones that matter for each change.

## Security scans

CI scans every pull request, and the Security workflow also runs every day. A scan fails on a high or critical finding; for a vulnerability, only on one that has a fix:

- **Trivy fs**: the Go modules, `build/Dockerfile`, the Kubernetes YAML and secrets
- **Opengrep**: static analysis of the Go code, the Dockerfile, the YAML, the workflows and the shell scripts, next to CodeQL; it fails on a finding of `ERROR` severity
- **Release dry run**: Trivy and Grype on the snapshot binaries, their SBOMs and both images, before anything is pushed
- **Published image**: Trivy and Grype on the image of the latest release, every day

Trivy fs, Opengrep and Published image send their full results to the repository's code scanning page. The Release workflow runs govulncheck, Trivy fs, and Trivy and Grype on images it builds from the tag, before it publishes anything.

The scanner versions are pinned, but the Trivy and Grype vulnerability databases aren't: each run downloads the current one. A database change can only add findings or, if it drops a record, hide one; it can't change what ships. Grype and govulncheck use their own databases, so one bad Trivy update doesn't hide a vulnerability from all three.

To run a scan locally on Linux amd64 or macOS arm64, install the pinned version and run the same command as the workflow:

```sh
hack/install-scanner.sh trivy "$TMPDIR/scanners"
"$TMPDIR/scanners/trivy" fs --scanners vuln,secret,misconfig --ignorefile .trivyignore.yaml \
  --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1 .
```

To accept a finding, add it to `.trivyignore.yaml` with a statement and an `expired_at` date, and scope a vulnerability to its package with `purls`. Mirror a vulnerability in `.grype.yaml` with a reason and an `# expires: YYYY-MM-DD` comment. For an Opengrep finding, add `# nosemgrep: RULE-ID -- REASON` on the line it reports, or on the line above. `hack/verify.sh exceptions` fails on an exception without a reason or past its date.

## Running the e2e test

`hack/e2e/kind.sh` runs the CLI against Argo CD on a local kind cluster. You need a kind cluster with Argo CD, a plain-HTTP OCI registry the node can reach, and `oras` 1.2 or later in the node image. It last passed with Argo CD 3.6.3, Kubernetes 1.35 and `oras` 1.3.0. Run it from the repository root:

```sh
hack/e2e/kind.sh run
```

The script builds the CLI for the node, pushes `test/e2e/gitops` as an OCI artifact, and waits until Argo CD syncs it and the Deployment runs with `--v=2`. The Job must complete and log `args: --v=2`. The app must be Healthy while the CronJob hasn't run yet. The Job carries `argocd.argoproj.io/sync-options: Force=true`, so Argo CD re-creates it whenever its arguments change. Its AppProject allows only the run's `gitops` repository, and a `repository` Secret holds the settings for that URL. Setup also checks that the AppProject refuses an Application for the run's `app-config` repository. Then it runs the cases in order, each from the state the one before left:

- **`publish`**: pushes `test/e2e/app-config/v1.yaml` as AppConfig `dev-1-<rev>`, then runs `examples/ci/render-newest.sh` and `examples/ci/publish-oci.sh` in the node. Once Argo CD syncs the new digest, the Deployment and its newest pod must run with `--e2e-message=v1`. The published tree must have no `.git` and pass `configupdater render --check` without flags.
- **`update`**: does the same with `v2.yaml` as `dev-2-<rev>` and expects `--e2e-message=v2`.
- **`denied`**: pushes `denied.yaml`, whose `e2e-secret-token` flag the policy denies, as `dev-3-<rev>`. `render-newest.sh` must exit 1 and leave the checkout as it was. The gitops tags and the `dev` digest don't change, and after a hard refresh Argo CD still runs the same revision and args. Then `v2.yaml` as `dev-4-<rev>` rolls forward.
- **`unchanged`**: runs both scripts again with no new AppConfig. `publish-oci.sh` must print `already holds this tree; nothing pushed`, and the gitops tags and the `dev` digest stay the same.
- **`ordering`**: pushes seqs 9 and 10, then a late `dev-3-3333333`. The job must render `dev-10-<rev>` and roll out `--e2e-message=v1`. Then it renders the late seq 3 and runs `publish-oci.sh` with `TAG_SEQ` 3, which must leave `dev` on seq 10.
- **`tie`**: pushes `dev-11-1111111` and `dev-11-2222222`. `render-newest.sh` must exit 1 and nothing publishes. Then `dev-12-<rev>` rolls forward.
- **`job`**: publishes `dev-13-<rev>` with whichever of `v1.yaml` and `v2.yaml` changes the Job's args. Argo CD must re-create the Job with a new uid, and it must complete and log `args: --v=2 --e2e-message=v1` (or `v2`). Then it starts a sync operation without a change, and the same Job must stay in place.
- **`cronjob`**: publishes `v2.yaml` as `dev-14-<rev>`, so the CronJob's template must carry `--e2e-message=v2`. The CronJob doesn't fire during a run, so the case starts Job `configupdater-e2e-cron-14` from it with `kubectl create job --from`. That Job must log `args: --v=2 --e2e-message=v2`.

The base tree also holds a Job and a CronJob that print their arguments. They run `public.ecr.aws/docker/library/redis:8.10.1-alpine` with `imagePullPolicy: Never`, so the image must already be on the node. The script never pulls it; on a fresh cluster, load it once:

```sh
docker pull public.ecr.aws/docker/library/redis:8.10.1-alpine
kind load docker-image public.ecr.aws/docker/library/redis:8.10.1-alpine --name argo-oci-test
```

The node has no `git`, so the cases run `publish-oci.sh` with `PUBLISH_WITHOUT_GIT=1`. The git mode that production uses is covered by `test/ci-scripts/run.sh`, which `hack/verify.sh scripts` runs without a cluster. To add a case, write a `case_<name>` function in the Cases section of `hack/e2e/kind.sh` and add its name to `all_cases`.

When the cases finish, the script deletes everything it created. It only creates objects named `configupdater-e2e*` with the label `app.kubernetes.io/managed-by: configupdater-e2e`, and it stops if a same-named object exists without that label. Before setup it records a count and hash of every other Application, AppProject and namespace name. The run fails unless, after cleanup, each of its own names is NotFound and the other names match that record.

Settings are environment variables with defaults, listed at the top of the script. The ones you'll use most:

- **`E2E_NODE`**: the kind node container, `argo-oci-test-control-plane` by default
- **`E2E_REGISTRY`**: the registry as the node sees it, `argo-oci-reg:5000` by default
- **`E2E_JOB_IMAGE`**: an image with `sh` for the Job and CronJob, already on the node, `public.ecr.aws/docker/library/redis:8.10.1-alpine` by default
- **`E2E_CASES`**: the cases to run after setup, for example `E2E_CASES=""` for setup and cleanup only
- **`E2E_KEEP`**: set to `1` to leave everything in place for debugging, then run `hack/e2e/kind.sh cleanup`

The registry repositories under `configupdater-e2e/run-<id>/` stay after a run, because the default `registry:2` image can't delete them.

## Running CI on GitLab

GitHub Actions in `.github/` is the canonical pipeline and the only one that publishes releases. If you mirror the repository to GitLab, `.gitlab/ci.yml` runs the same checks there, plus GitLab's SAST and secret detection. Set **Settings > CI/CD > General pipelines > CI/CD configuration file** to `.gitlab/ci.yml`.

## License for contributions

By contributing, you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
