package alertrules

import (
	"strings"
	"testing"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

// testSpec is spec.alerts for the dev environment of the example.
func testSpec() v1alpha1.Alerts {
	return v1alpha1.Alerts{
		Path: "monitoring/api-dev", Namespace: "api-dev", Environments: []string{"dev", "qc", "staging", "prod"},
		Severities: []string{"critical", "warning"}, RecordPrefix: "api:", MinInterval: "30s", MaxRange: "7d", Limit: 100,
		Rule: v1alpha1.RuleObject{Name: "api-alerts-dev", Namespace: "monitoring", Labels: map[string]string{"release": "kube-prometheus-stack"}},
		Labels: v1alpha1.AlertLabels{
			Set: map[string]v1alpha1.SetLabel{
				"cluster": {Value: "cluster-a", Reason: "routing keys on cluster"},
				"team":    {Value: "api", Reason: "routing keys on team"},
			},
			Allow: []string{"component", "env"},
			Deny:  []string{"env"},
		},
	}
}

func TestCheckExampleClean(t *testing.T) {
	if vs := Check(testSpec(), parseExample(t)); len(vs) != 0 {
		t.Errorf("Check = %v, want no violations", vs)
	}
}

func TestCheckRejects(t *testing.T) {
	alert := func(f *File) *Rule { return &f.Groups[1].Rules[0] }
	record := func(f *File) *Rule { return &f.Groups[0].Rules[0] }
	cases := []struct {
		name, key, want string
		edit            func(f *File)
	}{
		{"no severity", "ApiErrorRateHigh", "severity label is required", func(f *File) { delete(alert(f).Labels, "severity") }},
		{"unknown severity", "ApiErrorRateHigh", `severity "info" is not one of critical, warning`, func(f *File) { alert(f).Labels["severity"] = "info" }},
		{"no summary", "ApiErrorRateHigh", "annotations.summary is required", func(f *File) { alert(f).Annotations["summary"] = " " }},
		{"no interval", "", "interval is required", func(f *File) { f.Groups[1].Interval = "" }},
		{"short interval", "", "interval 10s is below the 30s minimum", func(f *File) { f.Groups[1].Interval = "10s" }},
		{"bad interval", "", "interval:", func(f *File) { f.Groups[1].Interval = "1.5m" }},
		{"bad for", "ApiErrorRateHigh", "for:", func(f *File) { alert(f).For = "5 minutes" }},
		{"bad keep firing", "ApiErrorRateHigh", "keep_firing_for:", func(f *File) { alert(f).KeepFiringFor = "-1m" }},
		{"reserved label", "ApiErrorRateHigh", "label __x is reserved", func(f *File) { alert(f).Labels["__x"] = "1" }},
		{"namespace label", "ApiErrorRateHigh", "label namespace is reserved", func(f *File) { alert(f).Labels["namespace"] = "api-prod" }},
		{"platform label", "ApiErrorRateHigh", "label cluster is set by the platform", func(f *File) { alert(f).Labels["cluster"] = "b" }},
		{"denied label", "ApiErrorRateHigh", "label env is denied by spec.alerts.labels.deny", func(f *File) { alert(f).Labels["env"] = "x" }},
		{"label not allowed", "ApiErrorRateHigh", "label owner is not in spec.alerts.labels.allow", func(f *File) { alert(f).Labels["owner"] = "x" }},
		{"severity on record", "api:request_latency_p95_ms", "label severity is not in spec.alerts.labels.allow", func(f *File) {
			record(f).Labels = map[string]string{"severity": "warning"}
		}},
		{"bad label name", "ApiErrorRateHigh", `label "a-b" must match`, func(f *File) { alert(f).Labels["a-b"] = "x" }},
		{"template in label", "ApiErrorRateHigh", "label component must not contain {{", func(f *File) { alert(f).Labels["component"] = "{{ $value }}" }},
		{"newline in label", "ApiErrorRateHigh", "label component contains a control character", func(f *File) { alert(f).Labels["component"] = "a\nb" }},
		{"zero width in expr", "ApiErrorRateHigh", "expr contains an invisible or formatting character (U+200B)", func(f *File) { alert(f).Expr += "\u200b" }},
		{"control in expr", "ApiErrorRateHigh", "expr contains a control character (U+000D)", func(f *File) { alert(f).Expr += "\r" }},
		{"unbalanced expr", "ApiErrorRateHigh", "expr has unbalanced parentheses", func(f *File) { alert(f).Expr = `up == 0) or (vector(0)` }},
		{"long range", "ApiErrorRateHigh", "range [8d] is longer", func(f *File) { alert(f).Expr = `rate(up[8d]) > 0` }},
		{"bitmap in annotation", "ApiErrorRateHigh", "annotation summary contains an invisible", func(f *File) { alert(f).Annotations["summary"] += "\u202e" }},
		{"bad annotation name", "ApiErrorRateHigh", `annotation "run-book" must match`, func(f *File) { alert(f).Annotations["run-book"] = "x" }},
		{"duplicate group", "", "group name appears more than once", func(f *File) { f.Groups[0].Name = "api-alerts" }},
		{"bad group name", "", "group name must match", func(f *File) { f.Groups[1].Name = "a/b" }},
		{"bad alert name", "a:b", "alert name must match", func(f *File) { alert(f).Alert = "a:b" }},
		{"ALERTS", "ALERTS", `alert name "ALERTS" is reserved by Prometheus`, func(f *File) { alert(f).Alert = "ALERTS" }},
		{"record prefix", "other:latency", `record must start with spec.alerts.recordPrefix "api:"`, func(f *File) { record(f).Record = "other:latency" }},
		{"bad record name", "api:a-b", "record name must match", func(f *File) { record(f).Record = "api:a-b" }},
		{"unknown env", "ApiErrorRateHigh", `configupdater_skip_envs names unknown environment "prd"`, func(f *File) { alert(f).SkipEnvs = []string{"prd"} }},
		{"duplicate env", "ApiErrorRateHigh", `configupdater_skip_envs names "dev" twice`, func(f *File) { alert(f).SkipEnvs = []string{"dev", "dev"} }},
		{"skip all", "ApiErrorRateHigh", "skips every environment", func(f *File) { alert(f).SkipEnvs = []string{"dev", "qc", "staging", "prod"} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := parseExample(t)
			c.edit(f)
			vs := Check(testSpec(), f)
			for _, v := range vs {
				if v.Rule == validate.RuleAlertPolicy && v.Key == c.key && strings.Contains(v.Message, c.want) {
					return
				}
			}
			t.Fatalf("Check = %v, want key %q and a message containing %q", vs, c.key, c.want)
		})
	}
}

func TestCheckQueryTemplate(t *testing.T) {
	for text, ok := range map[string]bool{
		"{{ $value | humanize }} in {{ $labels.namespace }}":      true,
		`{{ with $labels.job }}{{ . | toUpper }}{{ end }}`:        true,
		`{{ printf "%.2f" $value }} of {{ $externalLabels.env }}`: true,
		`{{ query "up" }}`:                       false,
		`{{query "up"}}`:                         false,
		`{{- with query "x" }}{{ end }}`:         false,
		`{{ ("}}"|len) | printf "up" | query }}`: false,
		`{{ tmpl "x" . }}`:                       false,
		`{{ call $value }}`:                      false,
		`{{ $value`:                              false,
	} {
		f := &File{Groups: []Group{{Name: "g", Interval: "1m", Rules: []Rule{{Alert: "A", Expr: "up == 0",
			Labels: map[string]string{"severity": "warning"}, Annotations: map[string]string{"summary": "s", "description": text}}}}}}
		vs := Check(testSpec(), f)
		if (len(vs) == 0) != ok {
			t.Errorf("annotation %q: Check = %v, want ok %v", text, vs, ok)
		}
	}
}

// U+2028 and U+2029 break lines in YAML, so they could hide text.
func TestCheckRejectsLineSeparators(t *testing.T) {
	for _, s := range []string{"\u2028", "\u2029"} {
		for name, edit := range map[string]func(r *Rule){
			"expr":       func(r *Rule) { r.Expr = "up # hidden" + s + "and more" },
			"annotation": func(r *Rule) { r.Annotations["description"] = "a" + s + "b" },
			"label":      func(r *Rule) { r.Labels["component"] = "a" + s + "b" },
		} {
			if vs := secCheck(t, edit); len(vs) == 0 {
				t.Errorf("Check accepted %U in the %s", []rune(s)[0], name)
			}
		}
	}
}
