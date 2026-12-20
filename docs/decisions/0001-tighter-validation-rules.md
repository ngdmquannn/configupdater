# 0001: Tighter validation rules

- Status: accepted
- Date: 2026-12-13

## Context

Review of the first implementation, `configupdater lint`, found inputs the Validation rules allowed but that a platform engineer would not expect to pass:

- A zero-width space in a value: `tru<U+200B>e` looks like `true` in a merge request diff.
- A workload named `../../x` or `api<U+202E>`, which ends up in file names, diffs and logs.
- A YAML merge key: `{<<: {a: "1"}, a: "2"}` sets a key twice without an anchor.
- `Bearer glpat-...`, which the start-anchored credential check missed.
- About 3,000 empty environments in 64 KiB, each of which re-validates every entry.

## Decision

The rules in the proposal now also reject:

- values with Unicode format characters (category Cf) or line and paragraph separators, not only bidirectional ones
- workload and environment names that aren't DNS-1123 labels
- YAML merge keys and explicit tags such as `!!binary`
- more than 64 workloads or 64 environments in one file
- credential prefixes anywhere in a value, plus AWS key IDs and JWTs
- more reserved env names: `NODE_EXTRA_CA_CERTS`, `GLIBC_TUNABLES`, `GCONV_PATH`, `SSLKEYLOGFILE`, `BASH_ENV`, `PYTHONPATH`, `PYTHONSTARTUP`, `PERL5OPT` and `RUBYOPT`

## Consequences

Some files that passed before now fail, for example a value with a soft hyphen or a workload named `API`. Kubernetes already requires container names to be DNS-1123 labels, so real workload names aren't affected. `MALLOC_*` stays allowed because `MALLOC_ARENA_MAX` is a common tuning setting.

Flags rendered with `render.as: Env` still need the env name rules, including reserved names. Lint can't apply them because it doesn't read the ConfigUpdater; the renderer will.
