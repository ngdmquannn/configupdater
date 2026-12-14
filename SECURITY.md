# Security policy

ConfigUpdater holds credentials that can write to GitOps repositories, so a bug in it can reach production. Please report vulnerabilities privately, even while the project is only a design.

## How to report a vulnerability

Don't open a public issue. Report it through [GitHub security advisories](https://github.com/ngdmquannn/configupdater/security/advisories/new) instead.

Include what you found, how to reproduce it and the impact you expect. I aim to reply within a week.

## Supported versions

There is no release yet. Once there is, security fixes go to the latest minor release.

## What's in scope

Reports in these areas are the most useful:

- ways for an `app-config.yaml` to set values the `ConfigUpdater` policy should reject, or to read secrets it shouldn't
- ways for a `ConfigUpdater` to use credentials outside the guardrails
- anything that makes the controller write outside `<dir>/app-config/`
- ways for developer-controlled text to reach a merge request title or description
