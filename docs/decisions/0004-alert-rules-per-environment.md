# 0004: Render alert rules into a PrometheusRule per environment

- Status: accepted
- Date: 2026-12-20

## Context

Application developers own their alert rules: what to watch, the thresholds and the severity. They change them several times a week. The platform team owns where the rules run and how alerts are routed. Each environment has its own namespace, such as `api-dev` or `api-prod`, and routing and access control key on `namespace`, `team` and `cluster`.

Today someone copies the developer's rule file by hand, edits it and pushes it. That's slow, and three things go wrong:

- **Lost namespace**: an aggregation that drops `namespace` gives an alert that routes nowhere.
- **Wrong team**: an alert without `team` inherits the platform default and pages the wrong people.
- **Skips that don't skip**: a rule meant to skip quiet environments uses `namespace!~"api-dev|api-qc"` in every selector. One missed selector, or an `absent()` in the rule, makes it fire there anyway.

Developers should keep editing one file, and only output that passes the checks should reach the cluster. No developer holds a token that writes to the cluster or to the GitOps repository.

Prometheus doesn't scope rules to a namespace here: `enforcedNamespaceLabel` is off, and rules may query series from any namespace. Two placements came up:

- **(a) One rule set per cluster**, in the monitoring namespace, with rules aggregating `by (namespace)`. A cluster can host several environments, such as dev and qc. They'd share every rule, and skipping dev would need a PromQL edit.
- **(b) One rule set per namespace**, locked to it by adding `namespace="<ns>"` to every selector with a PromQL parser, as prom-label-proxy does.

A per-selector lock breaks rules that read other namespaces on purpose. Gateway metrics carry the gateway's namespace and name the application only in a route label, so a rule derives `namespace` with `label_replace`. The lock also needs the Prometheus module, and the maintainer ruled it out for a binary that a CI job runs. `promtool check rules` from the official image already checks syntax as a CI step.

## Decision

A new command, `configupdater render-alerts`, renders one developer rule file into one PrometheusRule per ConfigUpdater, which is one environment. The platform team configures it in the new `alerts` section of the ConfigUpdater spec:

- **Rule types**: alerting and recording rules in a standard Prometheus rule file, and nothing else. A group accepts only `name`, `interval` and `rules`.
- **Placement**: the PrometheusRule is named `alerts.rule.name`, lives in `alerts.rule.namespace` (the rule namespace, such as `monitoring`) and carries `alerts.rule.labels`. The platform team maps environments to clusters: each cluster has a monitoring kustomization an Argo CD Application syncs, and it lists the `app-alerts/` directories of the environments on that cluster.
- **Balance check**: before wrapping, a small lexer reads each `expr`. It knows quoted strings, backtick strings and `#` comments, and proves that parentheses, brackets and braces balance. An expression such as `up) or (vector(1)` would otherwise escape the wrap, so it's rejected.
- **Scope wrap**: `render-alerts` then wraps every `expr`, recording rules included, with surrounding white space trimmed, as text in `(\n<expr>\n) and on (namespace) label_replace(vector(1), "namespace", "<ns>", "", "")`. `<ns>` is `alerts.namespace`, a DNS-1123 label, so it can't inject PromQL. The newline before `)` stops a trailing `# comment` from swallowing the closing parenthesis. The wrap limits what the rule outputs, not what each selector reads, so a gateway rule that derives `namespace` keeps working.
- **Query cost**: the lexer also rejects any `__name__` matcher other than `=` with a string literal, nested subqueries, any range longer than `alerts.maxRange` (default `7d`), and a subquery without an explicit resolution of at least `1m`. `render-alerts` sets each group's `limit` from `alerts.limit` (default 100, from 1 to 10000), so a rule whose result grows past it fails that evaluation.
- **Recording rule names**: every `record` starts with `alerts.recordPrefix`, which is required and contains `:`, such as `api:`. `ALERTS` and `ALERTS_FOR_STATE` are rejected. A recording rule can't write a series named like another team's metric or Prometheus's own alert series.
- **Skipping environments**: a rule carries the label `configupdater_skip_envs: "dev,qc"`. `render-alerts` leaves the rule out of those environments, lists it in a comment and strips the label from every output. It's a label because Prometheus rejects annotations on recording rules, so the developer's file stays valid for `promtool`. Per-environment thresholds are two rules whose skip lists don't overlap.
- **Labels**: `alerts.labels.set` adds labels such as `team` and `cluster` to alerting rules only, because a label on a recording rule changes the identity of the series it writes. Each set label needs a `reason`. Rule labels are deny-by-default: a name must match `alerts.labels.allow` and must not match `alerts.labels.deny`, and deny wins. `severity` is always allowed on alerting rules. `__*`, `namespace`, `alertname`, `configupdater_*` and every `alerts.labels.set` key are reserved. The label policy covers the labels a rule declares, not the labels its expression outputs, for example through `label_replace`.
- **Annotations**: `render-alerts` parses each annotation with Go's `text/template/parse` and accepts only functions from an allowlist of Prometheus template functions. `query`, `tmpl` and `slice` aren't on it, so an annotation can't run its own query across every namespace. Prometheus expands annotations on every evaluation, so only text, actions, `if` and `with` nodes are allowed: no `range`, variables, `define`, `template`, `block` or parenthesized pipelines. Numbers are plain decimals, `printf` widths and precisions have at most two digits (one for float precision) and `%c`, `%U`, `%#x` and `%#X` are rejected, `if` and `with` take only scalar pipelines, and a map such as `$labels` or `.` can't be printed. An estimate of the expanded size rejects an annotation above 48 KiB, so with label values, external labels and the external URL of at most 1 KiB, none expands past 64 KiB.
- **Checks**: the YAML-only checks in the proposal's [Validation rules](../proposals/0001-configupdater.md#validation-rules). They also reject a file without rules, which would delete every alert of the environment, line and paragraph separators and C1 control characters everywhere, and an `alerts.path` that isn't in clean form or passes through a symlink. The last directory of `alerts.path` is created on the first render when its parent exists. On any problem, nothing is written.
- **Output**: a Kustomization in `<alerts.path>/app-alerts/`: `kustomization.yaml` (kind `Kustomization`, `resources: [prometheusrule.yaml]`) and `prometheusrule.yaml`, each with the header `render` writes. This is a second write-back target, next to `<dir>/app-config/`.
- **Input**: a separate OCI repository with tags `<env>-<seq>-<rev>` and artifact type `application/vnd.ngdmquannn.configupdater.alertrules.v1+yaml`, holding one file, `alert-rules.yaml`. The highest `seq` wins, as for AppConfig. In v0.2.0 the CI variable `ALERTS_REPO` names the repository; the ConfigUpdater has no field for it yet.
- **Isolation**: alerts get their own command, CI job, repository, output directory and merge request branch, `configupdater-alerts/<name>`. A branch under `configupdater/<name>/` can't exist next to the branch `configupdater/<name>`. `render` never reads `alerts` and `render-alerts` never reads `targets`, so a broken rule file can't hold back a configuration change.
- **No PromQL in the binary**: neither the binary nor `go.mod` takes a `github.com/prometheus/*` module. CI runs `promtool check rules --lint-fatal` twice in the render job, on the developer's file before `render-alerts` and on the rendered rules after it, at the cluster's Prometheus minor version. The GitLab jobs take `promtool` from the Prometheus release archive at `PROMTOOL_URL`, checked against `PROMTOOL_SHA256`; this repository's CI uses `prom/prometheus` pinned by digest.

## Consequences

- **Never fires**: a rule whose result has no `namespace` label never fires. That covers an aggregation that drops `namespace` and a bare `absent()`. Nothing checks for it. It's silent, but it never routes an alert to another namespace. The proposal's [Alert rules](../proposals/0001-configupdater.md#alert-rules) section shows a pattern for absence alerts.
- **Routes, not reads**: the wrap makes an alert route only to its own namespace. A rule can still read every namespace's series, and its expression can output labels the policy never sees.
- **Evaluation cost**: each environment's rule evaluates its inner expression across every namespace on the cluster, then keeps one. A cluster that hosts three environments evaluates each expression three times.
- **Platform guarantees**: the wrap holds only while the platform team keeps the guarantees in the proposal's [Alert rules](../proposals/0001-configupdater.md#alert-rules) section.
- **Classic names only**: rule names and label names must match the classic Prometheus patterns. UTF-8 names are rejected.
- **No alerts-only ConfigUpdater**: `source` and `targets` stay required in v0.2.0. A platform team that wants only alerts still declares a target.
- **Merge requests only**: alerts reach the GitOps repository through a merge request. `publish-oci.sh` is unchanged and doesn't ship `app-alerts/`.
- **Two places check**: `render-alerts` catches policy problems and `promtool` catches syntax. A syntax error fails the render job at the first `promtool` run, before `render-alerts` reads the file.
- **Controller**: the controller planned for v0.3.0 reuses `internal/alertrules`.
- **Drift list**: item 2 in AGENTS.md now reads "Write-back targets Kustomize Components in `<dir>/app-config/` and, for alert rules, a Kustomization in `<alerts.path>/app-alerts/` (decision 0004)".

## Alternatives

- **`enforcedNamespaceLabel` in Prometheus**: it scopes rules without ConfigUpdater, but one Prometheus serves the whole cluster, so turning it on changes every rule, ServiceMonitor and PodMonitor at once. Platform rules that are cluster-wide by design, such as pod restarts across namespaces or gateway health, would each need `excludedFromEnforcement`. ServiceMonitors with `honorLabels` could lose the scraped `namespace` of kube-state-metrics and cAdvisor series. Rules that read gateway metrics would go silent.
- **A PromQL parser in the binary**: rejected by the maintainer. It adds the Prometheus module to a CLI that a CI job runs, while `promtool` already runs there. The per-selector lock it enables also silences gateway rules.
- **One rule set per cluster**: rejected because clusters host several environments. They'd share every rule, and a skip would need a PromQL edit.
- **A per-selector lock as an external CI step**: one more tool to pin and keep in step with Prometheus, with the same gateway problem.
- **Negative matchers for skipping**: every selector needs the matcher, and a rule with `absent()` or `or vector(0)` fires forever in the excluded namespace.
- **Developers publish rendered rules as an OCI artifact the GitOps engine tracks**: whoever can push decides what's applied, and checks in the application pipeline can be skipped.
- **A gate branch that CI promotes when green**: CI runs the pushed commit's own pipeline definition, so a developer can remove the checks.
- **Rendering at sync time with a config-management plugin**: it gates, but the output never lands in Git, so there's no diff or history.
- **A second source on the application's Argo CD Application**: the status shape changes from `revision` to `revisions`, and alert changes wait for the next deploy on manually synced environments.
