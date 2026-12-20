# Security policy

ConfigUpdater holds credentials that can write to GitOps repositories, so a bug in it can reach production. Please report vulnerabilities privately.

## How to report a vulnerability

Don't open a public issue. Report it through [GitHub security advisories](https://github.com/ngdmquannn/configupdater/security/advisories/new) instead.

Include what you found, how to reproduce it and the impact you expect. I aim to reply within a week.

## Supported versions

Security fixes go to the latest minor release. Before v1.0, a minor release (0.x.0) may break compatibility. A patch release (0.x.y) only adds fixes and features, and keeps the commands, flags and fields compatible.

## What's in scope

Reports in these areas are the most useful:

- ways for an `app-config.yaml` to set values the `ConfigUpdater` policy should reject, or to read secrets it shouldn't
- ways for a `ConfigUpdater` to use credentials outside the guardrails
- anything that makes the controller write outside `<dir>/app-config/`
- ways for `configupdater render` or the example CI scripts to write outside `<dir>/app-config/` or publish files Git doesn't track
- ways for developer-controlled text to reach a merge request title or description
