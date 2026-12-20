package v1alpha1

import (
	"strings"
	"testing"
)

const alertsSection = `  alerts:
    path: monitoring/api-dev
    namespace: api-dev
    environments: [dev, qc, prod]
    severities: [critical, warning]
    recordPrefix: "api:"
    rule:
      name: api-alerts-dev
      namespace: monitoring
      labels: {release: kube-prometheus-stack}
    labels:
      set:
        team: {value: api, reason: routing keys on team}
      allow: [component]
      deny: [env]
`

func withAlerts() string { return minimal + alertsSection }

func TestLoadAlertsDefaultsMinInterval(t *testing.T) {
	cu, err := Load([]byte(withAlerts()))
	if err != nil {
		t.Fatal(err)
	}
	if cu.Spec.Alerts == nil || cu.Spec.Alerts.MinInterval != "30s" || DefaultMinInterval != "30s" {
		t.Fatalf("alerts = %+v, want minInterval 30s", cu.Spec.Alerts)
	}
	if a := cu.Spec.Alerts; a.MaxRange != "7d" || a.Limit != 100 || DefaultMaxRange != "7d" || DefaultLimit != 100 {
		t.Errorf("maxRange %q, limit %d; want 7d and 100", a.MaxRange, a.Limit)
	}
	if got := cu.Spec.Alerts.Labels.Set["team"]; got.Value != "api" {
		t.Errorf("labels.set.team = %+v", got)
	}
}

func TestLoadWithoutAlerts(t *testing.T) {
	cu, err := Load([]byte(minimal))
	if err != nil {
		t.Fatal(err)
	}
	if cu.Spec.Alerts != nil {
		t.Errorf("alerts = %+v, want nil", cu.Spec.Alerts)
	}
}

func TestValidateAlerts(t *testing.T) {
	cases := []struct{ old, replacement, want string }{
		{"path: monitoring/api-dev", "path: /etc", "spec.alerts.path must be relative and must not contain .."},
		{"path: monitoring/api-dev", "path: monitoring/../..", "spec.alerts.path must be relative and must not contain .."},
		{"path: monitoring/api-dev", "path: 'monitoring/*'", "spec.alerts.path must not be a glob"},
		{"path: monitoring/api-dev", "path: ''", "spec.alerts.path is required"},
		{"path: monitoring/api-dev", "path: monitoring/api-dev/", `spec.alerts.path "monitoring/api-dev/" must be written as "monitoring/api-dev"`},
		{"path: monitoring/api-dev", "path: ./monitoring/api-dev", `spec.alerts.path "./monitoring/api-dev" must be written as "monitoring/api-dev"`},
		{"path: monitoring/api-dev", "path: monitoring//api-dev", `must be written as "monitoring/api-dev"`},
		{"namespace: api-dev", "namespace: Api_Dev", "spec.alerts.namespace"},
		{"environments: [dev, qc, prod]", "environments: [qc, prod]", `spec.alerts.environments must contain spec.environment "dev"`},
		{"environments: [dev, qc, prod]", "environments: [dev, qc, qc]", `spec.alerts.environments lists "qc" twice`},
		{"severities: [critical, warning]", "severities: []", "spec.alerts.severities needs at least one severity"},
		{"severities: [critical, warning]", "severities: ['{{x}}']", "spec.alerts.severities"},
		{"team: {value: api", "__x: {value: api", `spec.alerts.labels.set: "__x" is reserved`},
		{"team: {value: api", "namespace: {value: api", `spec.alerts.labels.set: "namespace" is reserved`},
		{"team: {value: api", "configupdater_skip_envs: {value: api", `spec.alerts.labels.set: "configupdater_skip_envs" is reserved`},
		{"team: {value: api", "team-name: {value: api", `spec.alerts.labels.set: "team-name" must be a label name`},
		{"reason: routing keys on team", "reason: ''", "spec.alerts.labels.set.team.reason is required"},
		{"value: api,", "value: '{{ $labels.x }}',", "spec.alerts.labels.set.team.value must not contain {{"},
		{"value: api,", "value: '',", "spec.alerts.labels.set.team.value is required"},
		{"allow: [component]", "allow: ['[']", `spec.alerts.labels.allow: invalid glob "["`},
		{"deny: [env]", "deny: ['[']", `spec.alerts.labels.deny: invalid glob "["`},
		{"severities: [critical, warning]", "severities: [critical]\n    minInterval: soon", "spec.alerts.minInterval"},
		{"severities: [critical, warning]", "severities: [critical]\n    minInterval: 1.5m", "spec.alerts.minInterval"},
		{"name: api-alerts-dev", "name: Api_Alerts", "spec.alerts.rule"},
		{`recordPrefix: "api:"`, `recordPrefix: ""`, "spec.alerts.recordPrefix is required"},
		{`recordPrefix: "api:"`, `recordPrefix: "api_"`, `spec.alerts.recordPrefix "api_" must contain ":"`},
		{`recordPrefix: "api:"`, `recordPrefix: "a-b:"`, `spec.alerts.recordPrefix "a-b:" must match`},
		{`recordPrefix: "api:"`, `recordPrefix: "api:"` + "\n    maxRange: 1.5d", "spec.alerts.maxRange"},
		{`recordPrefix: "api:"`, `recordPrefix: "api:"` + "\n    limit: -1", "spec.alerts.limit must be between 1 and 10000"},
		{`recordPrefix: "api:"`, `recordPrefix: "api:"` + "\n    limit: 10001", "spec.alerts.limit must be between 1 and 10000"},
		{"namespace: monitoring", "namespace: ''", "spec.alerts.rule"},
		{"labels: {release: kube-prometheus-stack}", "labels: {'a b': x}", `spec.alerts.rule.labels: key "a b"`},
		{"labels: {release: kube-prometheus-stack}", "labels: {release: 'a b'}", `spec.alerts.rule.labels.release: value "a b"`},
	}
	for _, c := range cases {
		t.Run(c.replacement, func(t *testing.T) {
			doc := strings.Replace(withAlerts(), c.old, c.replacement, 1)
			if doc == withAlerts() {
				t.Fatalf("replacement %q not found", c.old)
			}
			_, err := Load([]byte(doc))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Load = %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestParseDuration(t *testing.T) {
	for in, ok := range map[string]bool{
		"30s": true, "1m": true, "1h30m": true, "1d": true, "2w": true, "1y": true, "500ms": true, "0s": true,
		"": false, "1.5m": false, "-1s": false, "1m1h": false, "soon": false, "1": false, "1us": false,
	} {
		if _, err := ParseDuration(in); (err == nil) != ok {
			t.Errorf("ParseDuration(%q) = %v, want ok %v", in, err, ok)
		}
	}
	if d, _ := ParseDuration("1h30m"); d.Minutes() != 90 {
		t.Errorf("1h30m = %v", d)
	}
}
