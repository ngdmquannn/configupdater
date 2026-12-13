# Security policy

configupdater holds credentials that can write to GitOps repositories, so
vulnerabilities are taken seriously even while the project is young.

## Reporting a vulnerability

Please do not open a public issue. Report it privately through
[GitHub security advisories](https://github.com/ngdmquannn/configupdater/security/advisories/new).

Include what you found, how to reproduce it and the impact you expect. I aim to
reply within a week.

## Supported versions

There is no release yet. Once there is, security fixes go to the latest
minor release.

## Scope

Of particular interest:

- ways for an `app-config.yaml` to set values the `ConfigUpdater` policy should
  reject, or to read secrets it should not;
- ways for a `ConfigUpdater` to use credentials outside the guardrails;
- anything that makes the controller write outside `<dir>/app-config/`.
