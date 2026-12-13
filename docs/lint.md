# Lint app-config.yaml in CI

`configupdater lint` checks an `app-config.yaml` before it leaves the application repository. It applies the same validation rules the controller will apply, and it can check the file against the flag schema of a new image. Run it in CI so a bad name or a removed flag fails the pipeline instead of reaching the GitOps repository.

## Install

Release archives arrive with v0.1.0. Until then, build the command from source with Go 1.26 or later:

```sh
go install github.com/ngdmquannn/configupdater/cmd/configupdater@develop
```

### Verify a release download

Each release has a `checksums.txt` file with the SHA-256 of every archive, signed with a keyless [cosign](https://docs.sigstore.dev/) signature from the release workflow. Download the archive, `checksums.txt` and `checksums.txt.sigstore.json`, then check the signature and the archive:

```sh
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/ngdmquannn/configupdater/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --ignore-missing -c checksums.txt
```

In CI, pin the archive's SHA-256 instead, as the [CI example](../examples/ci/gitlab-ci.yml) does with `CONFIGUPDATER_SHA256`.

## Check the file

Run it with the path to the file:

```sh
configupdater lint app-config.yaml
```

The command checks the defaults in `workloads` and the result of merging each environment in `overrides`. To check only the defaults and one environment, add `--environment`:

```sh
configupdater lint --environment prod app-config.yaml
```

An environment with no overrides is valid; it uses the defaults.

## Check against a flag schema

A flag schema lists the flags and env names one image accepts. Pass the schema and the container in `workloads` that runs the image:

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

The exit status tells your pipeline what happened:

| Status | Meaning |
|---|---|
| 0 | No problems. |
| 1 | Problems found, or the file isn't a valid AppConfig. |
| 2 | Usage or I/O error, such as a missing file or `--schema` without `--container`. |

## What lint checks

Lint applies the rules from the proposal's [Validation rules](proposals/0001-configupdater.md#validation-rules) that need only the file:

- **Format**: one YAML document of at most 64 KiB, no anchors or aliases, no unknown keys, scalar values only
- **Names**: flag and passthrough names match `^[A-Za-z0-9][A-Za-z0-9._-]*$`, env names match `^[A-Za-z_][A-Za-z0-9_]*$`, with no leading dash
- **Values**: at most 256 bytes, no control or bidirectional characters, no `$(`, nothing that looks like a token or private key
- **Env names**: reserved names such as `LD_PRELOAD`, `HTTP_PROXY` and `PATH` are rejected, in any case
- **Limits**: at most 64 entries per container
- **Overrides**: every container in `overrides` exists in `workloads`

The controller also checks rules that need the ConfigUpdater or the base manifest, such as `policy`, flags already present in the base arguments, and env names that collide with passthrough names. Lint can't see those, so a file that passes lint can still be rejected there.
