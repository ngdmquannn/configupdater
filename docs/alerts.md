# Render alert rules per environment

From v0.2.0, `configupdater render-alerts` turns one Prometheus rule file that developers own into one PrometheusRule per environment. Every expression is wrapped so its alerts route only to that environment's namespace, and the platform team adds the routing labels. This page shows the developer's rule file, the platform team's `spec.alerts`, how to run the command and read its output, and what the cluster must guarantee. [CI](ci.md#render-alert-rules-in-gitlab-ci) sets up the GitLab jobs that run it. [Decision 0004](decisions/0004-alert-rules-per-environment.md) and [decision 0005](decisions/0005-alert-merge-requests-merge-automatically.md) record why it works this way.

## Who owns what

The work splits along what each side can be trusted with:

- **Developers** own `alert-rules.yaml` in the application repository: what to watch, the thresholds, the severity and which environments a rule skips. They hold no token that writes to the cluster or to the GitOps repository.
- **The platform team** owns the ConfigUpdater of each environment: the namespace every rule is scoped to, the labels that route alerts, such as `team` and `cluster`, the labels a rule may declare, and where the PrometheusRule lands. It also keeps the [platform guarantees](#platform-guarantees) below.

The developer's file reaches the cluster only through a merge request that a GitOps pipeline renders and checks. Alert merge requests may merge on their own once that pipeline passes; configuration merge requests never do.

## Write the rule file

`alert-rules.yaml` is a standard Prometheus rule file, shared by every environment. This is [`examples/alerts/alert-rules.yaml`](../examples/alerts/alert-rules.yaml):

```yaml
# A rule file as a developer writes it: the standard Prometheus layout,
# shared by every environment.
groups:
  - name: api-recording
    interval: 1m
    rules:
      - record: api:request_latency_p95_ms
        expr: max by (namespace, job, route) (http_request_duration_ms{job="api", quantile="0.95"})
  - name: api-alerts
    interval: 1m
    rules:
      - alert: ApiErrorRateHigh
        expr: sum by (namespace, job) (rate(http_requests_total{job="api", code=~"5.."}[5m])) > 1
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: API returns too many 5xx
          description: "{{ $value | humanize }} errors per second in {{ $labels.namespace }}"
      - alert: ApiSlowerThanBaseline
        # dev and qc get no real traffic, so latency there is noise.
        expr: |
          api:request_latency_p95_ms / api:request_latency_p95_ms:median7d > 2
            and on (namespace, job, route)
          sum by (namespace, job, route) (increase(http_requests_total{job="api"}[10m])) >= 60
        for: 10m
        labels:
          severity: warning
          configupdater_skip_envs: dev,qc
        annotations:
          summary: p95 latency is twice the 7-day baseline
```

Don't pin a namespace in a selector and don't set `namespace`, `team` or `cluster`: the render adds the scope and the platform's labels. Check the file with `promtool check rules --lint-fatal alert-rules.yaml` before you push it; the GitOps pipeline runs the same check first.

### Skip environments

The label `configupdater_skip_envs` lists, comma separated, the environments a rule is left out of. `ApiSlowerThanBaseline` above isn't rendered for `dev` or `qc`. The label never reaches the output, and the rendered file lists what it left out in a comment, such as `# skipped in dev: ApiSlowerThanBaseline`. Every name must appear in `spec.alerts.environments`, and a rule that skips every environment is rejected.

It's a label, not an annotation, because Prometheus rejects annotations on recording rules, so your file stays valid for `promtool`.

### Set a threshold per environment

Write the rule twice, with skip lists that don't overlap. Here production pages above one error per second and the other environments warn above five:

```yaml
      - alert: ApiErrorRateHigh
        expr: sum by (namespace, job) (rate(http_requests_total{job="api", code=~"5.."}[5m])) > 1
        for: 5m
        labels:
          severity: critical
          configupdater_skip_envs: dev,qc,staging
        annotations:
          summary: API returns too many 5xx
      - alert: ApiErrorRateHigh
        expr: sum by (namespace, job) (rate(http_requests_total{job="api", code=~"5.."}[5m])) > 5
        for: 5m
        labels:
          severity: warning
          configupdater_skip_envs: prod
        annotations:
          summary: API returns too many 5xx
```

Each environment then gets exactly one of the two, and `render-alerts` prints `(1 rule skipped in dev)` or `(1 rule skipped in prod)`.

### Keep namespace in the result

`render-alerts` wraps every expression, recording rules included, like this for `api-prod`:

```text
(
sum by (namespace, job) (rate(http_requests_total{job="api", code=~"5.."}[5m])) > 1
) and on (namespace) label_replace(vector(1), "namespace", "api-prod", "", "")
```

The wrap limits what a rule outputs, not what each selector reads. A rule whose result has no `namespace` label never fires: an aggregation such as `sum by (job)`, or a bare `absent(up{job="api"})`. Nothing reports it, and `promtool` passes it. Keep `namespace` in every `by` clause. For an absence alert, start from the namespaces that exist:

```yaml
      - alert: ApiTargetMissing
        expr: |
          group by (namespace) (kube_namespace_labels{namespace=~".+"})
            unless on (namespace) group by (namespace) (up{job="api"})
        for: 10m
        labels:
          severity: critical
        annotations:
          summary: No api target is scraped in {{ $labels.namespace }}
```

A rule can still read other namespaces on purpose. A rule on gateway metrics that derives `namespace` with `label_replace` keeps working. The label policy below covers the labels a rule declares, not the labels its expression outputs.

### What gets rejected

`render-alerts` reads the YAML and lexes each expression without parsing PromQL; `promtool` checks the PromQL. The proposal's [Validation rules](proposals/0001-configupdater.md#validation-rules) list every check. The ones you're most likely to meet:

- **File shape**: only `groups`; in a group only `name`, `interval` and `rules`, so `limit` and `query_offset` are rejected; exactly one of `alert` and `record` per rule; no YAML anchors, aliases or tags; at least one rule. A file without rules would delete every alert of the environment.
- **Groups**: unique names, and `interval` set and at least `spec.alerts.minInterval`.
- **Alerts**: a `severity` label from `spec.alerts.severities` and a non-empty `annotations.summary`.
- **Recording rules**: `record` starts with `spec.alerts.recordPrefix`, such as `api:`, and isn't `ALERTS` or `ALERTS_FOR_STATE`. A recording rule then can't write another team's series or Prometheus's own.
- **Labels**: `__*`, `namespace`, `alertname`, `configupdater_*` and every label the platform sets are reserved. Any other name must match `spec.alerts.labels.allow` and not `spec.alerts.labels.deny`; `severity` on an alert needs no allow entry. Values can't contain `{{`. Routing keys on these labels, so a rule can't pick its own route.
- **Expressions**: parentheses, brackets and braces balance outside strings and comments, so `up) or (vector(1)` can't close the wrap. A `__name__` matcher must be `=` with a string. Ranges and subquery ranges are at most `spec.alerts.maxRange`, a subquery names a resolution of at least `1m` (`[1h:5m]`, not `[1h:]`), and subqueries don't nest. A selector must name its metric: `{job=~".+"}` and `rate({job="x"}[5m])` are rejected. These bound what one evaluation reads on the shared Prometheus.
- **Annotations**: Prometheus expands them on every evaluation with its own access, so they may only print. Print one value at a time, such as `{{ $labels.pod }}` or `{{ $value | humanize }}`, and use `if` or `with` on one value, such as `{{ if gt $value 1.5 }}`. Rejected: the functions `query`, `tmpl` and `slice`; `range`, variables, `define`, `template` and `block`; printing a map such as `$labels` or `.`; `and`, `or` and `index` inside `if` and `with`; numbers other than plain decimals such as `0.95`; `printf` widths and precisions over two digits, float precisions over one digit, `%c`, `%U`, `%#x` and `%#X`. With label values of at most 1 KiB, an annotation that passes expands to at most 64 KiB; the check rejects any whose estimate exceeds 48 KiB.
- **Characters**: no invisible or formatting characters, line or paragraph separators, or control characters other than newline and tab in expressions and annotations.
- **Limits**: 64 KiB per file, 32 groups, 128 rules, 4 KiB per expression, 1 KiB per label or annotation value, 16 labels and 16 annotations per rule, 256 KiB of output.

Rule names and label names use the classic Prometheus syntax; UTF-8 names are rejected.

## Configure spec.alerts

The platform team adds `alerts` to the ConfigUpdater of each environment. `render-alerts` reads it and never reads `targets`, and `render` never reads `alerts`, so a broken rule file can't hold back a configuration change. `source` and `targets` are still required in v0.2.0, so a ConfigUpdater for alerts alone still declares a target. This is the alerts part of [`examples/alerts/configupdater-prod.yaml`](../examples/alerts/configupdater-prod.yaml):

```yaml
spec:
  environment: prod
  alerts:
    # render-alerts writes prod/app-alerts/.
    path: prod
    # Every rule keeps only results whose namespace label is api-prod.
    namespace: api-prod
    # The names configupdater_skip_envs may list.
    environments: [dev, qc, staging, prod]
    severities: [critical, warning]
    recordPrefix: "api:"
    # The Prometheus rule selector picks PrometheusRules in monitoring with
    # this label.
    rule:
      name: api-alerts-prod
      namespace: monitoring
      labels:
        release: kube-prometheus-stack
    labels:
      set:
        cluster:
          value: cluster-b
          reason: routing and access control key on cluster, namespace and team
        team:
          value: api
          reason: without it the alert gets the platform default and pages the wrong team
      allow: [component]
      deny: [env]
```

The fields of `spec.alerts`:

| Field | Default | What it does |
|---|---|---|
| `path` | required | Directory in the GitOps checkout that gets `app-alerts/`, written in clean form: `prod`, not `prod/` or `./prod`. No `..`, no glob, no symlink. On the first render the last directory is created if its parent exists. |
| `namespace` | required | The environment's namespace, a DNS-1123 label. Every expression is scoped to it. |
| `environments` | required | Every environment a rule may skip, DNS-1123 labels without duplicates. Must contain `spec.environment`. |
| `severities` | required | The values the `severity` label of an alert may take; at least one. |
| `recordPrefix` | required | The prefix of every `record` name. Must contain `:`, such as `api:`. |
| `minInterval` | `30s` | The shortest group `interval` accepted. |
| `maxRange` | `7d` | The longest range or subquery range an expression may use. |
| `limit` | `100` | Written to each group's `limit`, from 1 to 10000. A rule whose result grows past it fails that evaluation. |
| `rule.name`, `rule.namespace` | required | Name and namespace of the PrometheusRule, such as `monitoring`. |
| `rule.labels` | none | Labels on the PrometheusRule object, such as the one the Prometheus rule selector expects. |
| `labels.set` | none | Labels added to every alerting rule, each with a `value` (one line, at most 1 KiB, no `{{`) and a required `reason`. Recording rules get none, because a label changes the identity of the series they write. |
| `labels.allow`, `labels.deny` | none | Globs, such as `app_*`, of the label names a rule may declare. Deny wins. With no `allow`, a rule may declare only `severity`. |

Durations use the Prometheus format: `30s`, `5m`, `1h30m`, `7d`.

### Size the group limit

> **Warning**: a rule whose result grows past `limit` fails every evaluation, and neither `promtool` nor `render-alerts` can see that coming. For a recording rule, every alert that reads its series then stays inactive, with nothing firing. A recording rule `by (route, code)` on a mid-size API can pass 100 series on its own.

Developers: aggregate a recording rule down to what the alert needs, such as `sum by (namespace, job)` instead of `by (route, code)`.

Platform team: alert on failing rule evaluations in a rule file you own, and watch `prometheus_rule_group_last_evaluation_samples` to see a group grow:

```yaml
groups:
  - name: rule-health
    interval: 1m
    rules:
      - alert: RuleGroupEvaluationFailing
        expr: increase(prometheus_rule_evaluation_failures_total[10m]) > 0
        for: 15m
        labels:
          severity: warning
          team: platform
        annotations:
          summary: Rules in group {{ $labels.rule_group }} fail to evaluate
```

`spec.alerts.labels.set` can't set `severity`, which every alert declares itself; `render-alerts` reports it as a problem with the ConfigUpdater and exits 2.

In v0.2.0 the rule file comes from the repository the CI variable `ALERTS_REPO` names; `spec.alerts` has no field for it yet.

## Run render-alerts

Pass the ConfigUpdater, the GitOps checkout and the rule file. `--rule-file` also writes the rendered groups as a plain rule file for `promtool`:

```sh
configupdater render-alerts --config configupdater-dev.yaml --gitops gitops \
  --rule-file rules-dev.yaml alert-rules.yaml
```

It prints one line per run:

```text
dev/app-alerts: written (1 rule skipped in dev)
```

A second run with the same input prints `dev/app-alerts: unchanged (1 rule skipped in dev)` and touches nothing. In CI, `--source` and `--digest` record the artifact in the header of each file; without them the header says `source: local`. Then check the rendered rules:

```sh
promtool check rules --lint-fatal rules-dev.yaml
```

```text
Checking rules-dev.yaml
  SUCCESS: 2 rules found
```

Problems use the format of [`lint`](lint.md#read-the-output), `file: environment/group/rule: message`, one per line on standard output. A problem with a whole group leaves out the rule. If any check fails, nothing is written:

```text
bad-rules.yaml: prod/api-alerts/ApiErrorRateHigh: __name__ matchers must be = with a string
bad-rules.yaml: prod/api-alerts/ApiErrorRateHigh: label cluster is set by the platform
bad-rules.yaml: prod/api-alerts/ApiLatencyWeek: range [30d] is longer than spec.alerts.maxRange 7d
bad-rules.yaml: prod/api-recording: interval 15s is below the 30s minimum
```

The exit status tells your pipeline what happened:

| Status | Meaning |
|---|---|
| 0 | Written or unchanged. |
| 1 | Problems in the rule file: YAML, unknown fields, limits or the checks above. |
| 2 | A usage or I/O error, an invalid ConfigUpdater or no `spec.alerts`, such as `configupdater render-alerts: noalerts.yaml: spec.alerts is not set`. |

A PromQL syntax error passes `render-alerts` and fails `promtool`, which runs before and after it in the [CI job](ci.md#render-alert-rules-in-gitlab-ci).

## Where developers see problems

A rule file goes through two checks after you push it, in two places:

- **The application pipeline**: the `alert-rules-check` job in [`gitlab-ci.yml`](../examples/ci/gitlab-ci.yml) runs `promtool check rules --lint-fatal alert-rules.yaml` from a `prom/prometheus` image pinned by digest, in merge requests and before `publish-alert-rules`. It catches YAML and PromQL errors in your own merge request.
- **The GitOps pipeline**: the problems `render-alerts` reports, such as labels, reserved names, ranges and template rules, show up only in the log of the render job in the GitOps project. That job fails on every scheduled run until you publish a fixed file with a higher `seq`.

So the platform team should give developers read access to the render job logs of the GitOps project, or forward each failure to them. Developers can also run `render-alerts` locally against a copy of the ConfigUpdater file, as [Run render-alerts](#run-render-alerts) shows.

In the CI log, a problem names the temporary file the job pulled, such as `/tmp/tmp.XXXXXX/pull/alert-rules.yaml: prod/api-alerts/ApiErrorRateHigh: label cluster is set by the platform`, not `alert-rules.yaml:`. The rest of the line is the same.

## What it writes

`<path>/app-alerts/` is a plain Kustomization, not a Component, with two files. Each starts with the header `render` writes. This is [`examples/alerts/gitops/dev/app-alerts/kustomization.yaml`](../examples/alerts/gitops/dev/app-alerts/kustomization.yaml):

```yaml
# Code generated by configupdater. DO NOT EDIT.
# source: registry.example.com/api/alert-rules:dev-12-abcdef12
# digest: sha256:0000000000000000000000000000000000000000000000000000000000000000
# configupdater: configupdater-system/api-dev (environment: dev)
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - prometheusrule.yaml
```

`prometheusrule.yaml` holds the PrometheusRule named `rule.name` in `rule.namespace`, with `rule.labels`, each group's `limit`, the wrapped expressions as literal blocks and the platform's labels on alerting rules. The start of the dev file:

```yaml
# Code generated by configupdater. DO NOT EDIT.
# source: registry.example.com/api/alert-rules:dev-12-abcdef12
# digest: sha256:0000000000000000000000000000000000000000000000000000000000000000
# configupdater: configupdater-system/api-dev (environment: dev)
# skipped in dev: ApiSlowerThanBaseline
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: api-alerts-dev
  namespace: monitoring
  labels:
    release: kube-prometheus-stack
```

A group left with no rules is dropped. The file of `--rule-file` holds the same `groups` and nothing else.

The platform team decides which cluster loads which environment. Each cluster has a monitoring kustomization, synced by one Argo CD Application, that lists the `app-alerts/` directories of the environments it hosts. [`examples/alerts/gitops/monitoring/kustomization.yaml`](../examples/alerts/gitops/monitoring/kustomization.yaml) lists dev and prod, and `kubectl kustomize examples/alerts/gitops/monitoring` builds both PrometheusRules.

## Platform guarantees

The wrap scopes a rule only while the platform team keeps these, from the proposal's [Alert rules](proposals/0001-configupdater.md#alert-rules) section:

1. Prometheus selects PrometheusRules in `rule.namespace` that carry `rule.labels`, and doesn't set `enforcedNamespaceLabel` there.
2. Each environment's series carry `namespace=<spec.alerts.namespace>`, or the rule derives it. `honorLabels` stays on for kube-state-metrics and cAdvisor, and off for application ServiceMonitors and PodMonitors, so an application can't export series labelled with another namespace.
3. Each `app-alerts/` directory is listed only by the monitoring kustomization of the cluster hosting that environment.
4. Alertmanager routes, inhibitions and silences use only platform-set or reserved labels: the `labels.set` keys, `namespace`, `alertname`, and `severity`, whose values are limited to `severities`.
5. Prometheus sets `--query.max-samples` and `--query.timeout`, which bound every rule evaluation.
6. The render job runs in the GitOps repository's pipeline, where developers can't change it ([decision 0002](decisions/0002-render-in-ci.md)).
7. Label values, external labels and the external URL are at most 1 KiB, for example with `label_value_length_limit` in every scrape config. The annotation size check assumes it: with longer values an annotation can expand past 64 KiB on every evaluation.

Recommended: the Argo CD AppProject that syncs the monitoring kustomization allows only `monitoring.coreos.com/PrometheusRule` in the rule namespace.

Each environment's rule evaluates its inner expression across every namespace on the cluster, then keeps one. A cluster hosting three environments evaluates each expression three times.

## Troubleshoot

Each line below is a message `render-alerts` prints, with what to change:

| Message | Fix |
|---|---|
| `label cluster is set by the platform` | Remove the label; `spec.alerts.labels.set` adds it. |
| `label owner is not in spec.alerts.labels.allow` | Ask the platform team to allow it, or remove it. |
| `label env is denied by spec.alerts.labels.deny` | Remove the label. |
| `label namespace is reserved` | Remove it; the wrap sets the scope. |
| `severity "page" is not one of critical, warning` | Use a value from `spec.alerts.severities`. |
| `annotations.summary is required` | Add a `summary` annotation to the alert. |
| `record must start with spec.alerts.recordPrefix "api:"` | Rename the recording rule, and every rule that reads it. |
| `interval 15s is below the 30s minimum` | Raise the group's `interval`. |
| `__name__ matchers must be = with a string` | Select metrics by name, one per selector. |
| `range [30d] is longer than spec.alerts.maxRange 7d` | Shorten the range, or record a daily series and read that. |
| `subquery [1h:] needs a resolution of at least 1m` | Write the step, such as `[1h:1m]`. |
| `nested subqueries are not allowed` | Record the inner subquery as a series first. |
| `expr has unbalanced parentheses` | Fix the brackets; a `#` comment or a string may hide one. |
| `selector {…} has no metric name: name the metric, as in http_requests_total{…}` | Name the metric in the selector. |
| `configupdater_skip_envs names unknown environment "prd"` | Use a name from `spec.alerts.environments`. |
| `the rule skips every environment; delete it instead` | Delete the rule, or skip fewer environments. |
| `annotation runbook: function "query" not defined` | Annotations can't run queries; record the value or link to a dashboard. |
| `annotation summary: range is not allowed` | Print the labels you need one by one. |
| `annotation summary: $labels holds every label or the whole alert; print one label, such as $labels.pod` | Print one label. |
| `annotation description: can expand to more than 48 KiB with 1 KiB label values; print fewer labels or escape less` | Print fewer values, or escape fewer of them. |
| `annotation summary: function "slice" not defined` | Print the whole label value. |
| `annotation a5: . holds every label or the whole alert; print one label, such as $labels.pod` | Print one label. |
| `annotation a4: if and with may not call and; it doesn't return a string or a number` | Test one value per `if`, and nest them. |
| `annotation a1: number 1e9 must be a plain decimal such as 0.95, with at most 12 digits before the point and 3 after` | Write the number out, such as `1000000000`. |
| `annotation a2: printf %c and %U are not allowed; they can print any character` | Print the value with `%s` or `%d`. |
| `annotation a6: printf float precision is limited to one digit` | Use a precision such as `%.2f`. |
| `line 2: YAML anchors and aliases are not allowed` | Write the YAML out in full. |
| `line 4: unknown field limit` | Remove it; `spec.alerts.limit` sets each group's `limit`. |
| `file has no rules` | Add a rule. To remove every alert, ask the platform team to remove `spec.alerts`. |

`spec.alerts` problems exit 2 and name the field, such as `spec.alerts.recordPrefix "api" must contain ":", such as "api:"` or `spec.alerts.path "prod/" must be written as "prod"`.
