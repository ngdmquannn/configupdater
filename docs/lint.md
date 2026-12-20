# Lint app-config.yaml in CI

`configupdater lint` checks an `app-config.yaml` before it leaves the application repository. It applies the validation rules that need only the file, and it can check the file against the flag schema of a new image. Run it in CI so a bad name or a removed flag fails the pipeline instead of reaching the GitOps repository.

## Install

From v0.1.0, download the archive for your platform from the [releases page](https://github.com/ngdmquannn/configupdater/releases) and verify it as shown below, or, from v0.2.0, [use the container image](#use-the-container-image). To build from source instead, use Go 1.27 or later:

```sh
go install github.com/ngdmquannn/configupdater/cmd/configupdater@latest
```

`@latest` picks the newest release tag.

### Verify a release download

Each release has a `checksums.txt` file with the SHA-256 of every archive and of its SPDX SBOM (`<archive>.sbom.json`), signed with a keyless [cosign](https://docs.sigstore.dev/) signature from the release workflow. Download the archive, `checksums.txt` and `checksums.txt.sigstore.json`, then check the signature and the archive:

```sh
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/ngdmquannn/configupdater/\.github/workflows/release\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --ignore-missing -c checksums.txt
```

In CI, pin the archive's SHA-256 instead, as the [CI example](../examples/ci/gitlab-ci.yml) does with `CONFIGUPDATER_SHA256`.

### Use the container image

From v0.2.0, each release also publishes `ghcr.io/ngdmquannn/configupdater` for `linux/amd64` and `linux/arm64`. Each release tags the image twice, as `vX.Y.Z` and `X.Y`, and never as `latest`. `X.Y` moves to each patch release, so pin the image by digest. Look the digest up once:

```sh
docker buildx imagetools inspect ghcr.io/ngdmquannn/configupdater:v0.2.0 \
  --format '{{ .Manifest.Digest }}'
```

`<digest>` below is the whole `sha256:…` value it prints. The release workflow signs that digest with a keyless cosign signature. Use cosign v3 or later; it reads the Sigstore bundle the release attaches. Check the signature against the release you looked up before you use the image:

```sh
cosign verify ghcr.io/ngdmquannn/configupdater@<digest> \
  --certificate-identity https://github.com/ngdmquannn/configupdater/.github/workflows/release.yml@refs/tags/v0.2.0 \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

To accept any release instead, replace `--certificate-identity` with the regular expression below. It passes an image from any `vX.Y.Z` tag, so keep the digest pinned:

```sh
  --certificate-identity-regexp '^https://github\.com/ngdmquannn/configupdater/\.github/workflows/release\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+$'
```

The image also carries an SPDX SBOM for each platform, and the signature covers it. To read the one for `linux/amd64`:

```sh
docker buildx imagetools inspect ghcr.io/ngdmquannn/configupdater@<digest> \
  --format '{{ json (index .SBOM "linux/amd64").SPDX }}'
```

The entrypoint is `configupdater`, so pass the subcommand to `docker run`. The image runs as UID 65532, so the files you mount must be readable by other users:

```sh
docker run --rm -v "$PWD:/work" -w /work \
  ghcr.io/ngdmquannn/configupdater@<digest> lint app-config.yaml
```

In GitLab CI, set `entrypoint: [""]`. Otherwise the runner passes the job's shell to `configupdater` and the job fails before the script runs. The image starts from an empty base and adds a few pinned Alpine packages: musl, the CA certificates and busybox. So the script gets `/bin/sh` and the busybox commands, such as `cat`, `sed`, `awk` and `grep`:

```yaml
lint-app-config:
  stage: test
  image:
    name: ghcr.io/ngdmquannn/configupdater:v0.2.0@<digest>
    entrypoint: [""]
  rules:
    - changes: [app-config.yaml]
  script:
    - configupdater version
    - configupdater lint app-config.yaml
```

The image has no `apk`, so a job can't install packages in it, and it has no `git`, `curl`, `jq` or `oras`. Jobs that need them, such as the [CI example](../examples/ci/gitlab-ci.yml) jobs that push artifacts and the [GitOps render jobs](ci.md), use the release archive in an Alpine image instead.

If `docker pull` fails with `denied`, the package isn't public yet.

### Check the installed version

From v0.1.1, `configupdater version` prints one line on standard output and exits 0; `configupdater --version` does the same. The binary from a release archive prints the tag, the commit and the commit date:

```text
configupdater v0.1.1 (commit 3f9c1e27a0b4, 2026-12-21T10:00:00Z)
```

Other builds print what Go recorded:

- **`go install` with `@latest` or `@v0.1.1`**: the tag only, `configupdater v0.1.1`
- **`go build` in a checkout**: the version Go derives from Git, then the commit and its date, as in `configupdater v0.1.2-0.20261221100000-3f9c1e27a0b4 (commit 3f9c1e27a0b4, 2026-12-21T10:00:00Z)`. On a tagged commit the version is the tag. Uncommitted changes add `+dirty` to the version and `-dirty` to the commit.
- **`go run`, or a build with `-buildvcs=false`**: `configupdater devel`

The [CI example](../examples/ci/gitlab-ci.yml) runs it before `lint`, so the job log shows which build checked the file.

## Check the file

Run it with the path to the file:

```sh
configupdater lint app-config.yaml
```

The command checks the defaults in `workloads` and the result of merging each environment in `overrides`. To check only the defaults and one environment, add `--environment`:

```sh
configupdater lint --environment prod app-config.yaml
```

If `--environment` names an environment with no overrides, lint checks the defaults and prints a note on standard error, so a misspelled name doesn't pass unnoticed.

## Check against a flag schema

A flag schema lists the flags and env names one image accepts. Passthrough names count as flags. Pass the schema and the container in `workloads` that runs the image:

```sh
configupdater lint --schema flagschema.json --container api app-config.yaml
```

This catches a flag that was removed from the code but is still set in `app-config.yaml`. The [CI example](../examples/ci/gitlab-ci.yml) runs it after the build and before the image gets a deployable tag.

## Read the output

Each problem is one line on standard output, in the form `file: environment/container/name: message`. Problems in the defaults show `defaults` as the environment and are reported once:

```text
app-config.yaml: defaults/api/-shutdown-timeout: flag name starts with a dash; write "shutdown-timeout", argTemplate adds the dashes
app-config.yaml: prod/api/http_proxy: http_proxy is a reserved environment variable and can't be set
app-config.yaml: staging/api/debug: value contains "$("; list the variable under passthrough instead
```

A problem with a whole container, such as too many entries, leaves out the name: `file: environment/container: message`. If the file can't be parsed, each line is `file: message`, usually with a line number.

The exit status tells your pipeline what happened:

| Status | Meaning |
|---|---|
| 0 | No problems. |
| 1 | Problems found, or the file isn't a valid AppConfig. |
| 2 | Usage or I/O error, such as a missing file, an invalid flag schema or `--schema` without `--container`. |

## What lint checks

Lint applies the rules from the proposal's [Validation rules](proposals/0001-configupdater.md#validation-rules) that need only the file:

- **Format**: one YAML mapping of at most 64 KiB in valid UTF-8, with no anchors, aliases, merge keys, explicit tags, or unknown or duplicate keys, and scalar values only
- **Names**: flag and passthrough names match `^[A-Za-z0-9][A-Za-z0-9._-]*$`, env names match `^[A-Za-z_][A-Za-z0-9_]*$`, and a leading dash gets its own error; workload and environment names are DNS-1123 labels
- **Values**: at most 256 bytes, no control, invisible or bidirectional characters, no `$(`, nothing that looks like a token or private key
- **Env names**: reserved names such as `LD_PRELOAD`, `HTTP_PROXY` and `PATH` are rejected regardless of letter case, and an env name can't also be listed under `passthrough`
- **Limits**: at most 64 entries per container, 64 containers and 64 environments
- **Overrides**: every container in `overrides` exists in `workloads`

The controller also checks rules that need the ConfigUpdater or the base manifest: `policy`, flags already present in the base arguments, env names that collide with a `$(NAME)` reference in the base container, and env name rules for flags rendered with `render.as: Env`. Lint can't see those, so a file that passes lint can still be rejected there.
