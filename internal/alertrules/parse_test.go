package alertrules

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// exampleDir holds the rule file every test here starts from, and what
// render-alerts writes from it for dev and prod.
const exampleDir = "../../examples/alerts"

func readExample(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(exampleDir + "/alert-rules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func parseExample(t *testing.T) *File {
	t.Helper()
	f, err := Parse(readExample(t))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestParseExample(t *testing.T) {
	f := parseExample(t)
	if len(f.Groups) != 2 || len(f.Groups[0].Rules) != 1 || len(f.Groups[1].Rules) != 2 {
		t.Fatalf("groups = %+v, want 2 groups with 1 and 2 rules", f.Groups)
	}
	g := f.Groups[1]
	if g.Name != "api-alerts" || g.Interval != "1m" || g.Line != 9 {
		t.Errorf("group = %q %q line %d", g.Name, g.Interval, g.Line)
	}
	r := g.Rules[0]
	if r.Name() != "ApiErrorRateHigh" || r.For != "5m" || r.Labels["severity"] != "critical" || r.Annotations["summary"] == "" || r.Line != 12 {
		t.Errorf("rule = %+v", r)
	}
	if rec := f.Groups[0].Rules[0]; rec.Name() != "api:request_latency_p95_ms" || rec.Record == "" || rec.Alert != "" {
		t.Errorf("recording rule = %+v", rec)
	}
}

func TestParseSkipEnvs(t *testing.T) {
	r := parseExample(t).Groups[1].Rules[1]
	if !reflect.DeepEqual(r.SkipEnvs, []string{"dev", "qc"}) {
		t.Errorf("SkipEnvs = %q, want [dev qc]", r.SkipEnvs)
	}
	if _, ok := r.Labels[SkipEnvsLabel]; ok || len(r.Labels) != 1 {
		t.Errorf("labels = %v, want only severity", r.Labels)
	}
	if !strings.Contains(r.Expr, "\n  and on (namespace, job, route)\n") {
		t.Errorf("expr lost its lines: %q", r.Expr)
	}
}

// rules returns a file with one group holding n copies of rule.
func rules(n int, rule string) string {
	var b strings.Builder
	b.WriteString("groups:\n  - name: g\n    interval: 1m\n    rules:\n")
	for i := 0; i < n; i++ {
		b.WriteString(rule)
	}
	return b.String()
}

func TestParseRejects(t *testing.T) {
	alert := "      - {alert: A, expr: up == 0, labels: {severity: warning}, annotations: {summary: s}}\n"
	manyGroups := "groups:\n" + strings.Repeat("  - {name: g, interval: 1m, rules: []}\n", MaxGroups+1)
	labels, annotations := "", ""
	for i := 0; i <= MaxLabels; i++ {
		labels += fmt.Sprintf("l%d: x, ", i)
		annotations += fmt.Sprintf("a%d: x, ", i)
	}
	cases := map[string]struct{ doc, want string }{
		"both":            {rules(1, "      - {alert: A, record: b, expr: up}\n"), "line 5: rule \"A\": set exactly one of alert and record"},
		"neither":         {rules(1, "      - {expr: up}\n"), "set exactly one of alert and record"},
		"no expr":         {rules(1, "      - {alert: A}\n"), "expr is required"},
		"unknown field":   {rules(1, "      - {alert: A, expr: up, foo: 1}\n"), "unknown field foo"},
		"unknown group":   {"groups:\n  - {name: g, limit: 1, rules: []}\n", "unknown field limit"},
		"group labels":    {"groups:\n  - {name: g, labels: {a: b}, rules: []}\n", "unknown field labels"},
		"group offset":    {"groups:\n  - {name: g, query_offset: 1m, rules: []}\n", "unknown field query_offset"},
		"group tenants":   {"groups:\n  - {name: g, source_tenants: [a], rules: []}\n", "unknown field source_tenants"},
		"too many groups": {manyGroups, "33 groups; the limit is 32"},
		"too many rules":  {rules(MaxRules+1, alert), "129 rules; the limit is 128"},
		"big expr":        {rules(1, "      - {alert: A, expr: '"+strings.Repeat("1+", 2100)+"1'}\n"), "expr is larger than 4 KiB"},
		"big value":       {rules(1, "      - {alert: A, expr: up, annotations: {summary: '"+strings.Repeat("x", 1025)+"'}}\n"), "annotation summary is larger than 1 KiB"},
		"many labels":     {rules(1, "      - {alert: A, expr: up, labels: {"+labels+"}}\n"), "17 labels; the limit is 16"},
		"many annotations": {rules(1, "      - {alert: A, expr: up, annotations: {"+annotations+"}}\n"),
			"17 annotations; the limit is 16"},
		"record annotations": {rules(1, "      - {record: a:b, expr: up, annotations: {summary: s}}\n"), "annotations are only allowed on alerting rules"},
		"record for":         {rules(1, "      - {record: a:b, expr: up, for: 5m}\n"), "for is only allowed on alerting rules"},
		"record keep firing": {rules(1, "      - {record: a:b, expr: up, keep_firing_for: 5m}\n"), "keep_firing_for is only allowed on alerting rules"},
		"label not a string": {rules(1, "      - {alert: A, expr: up, labels: {a: [1]}}\n"), "line 5"},
		"empty":              {"", "file is empty"},
		"comment only":       {"# nothing\n", "file is empty"},
		"not a mapping":      {"- a\n", "file must be a YAML mapping with groups"},
		"alias":              {"groups: &g []\n", "anchors and aliases"},
		"oversize":           {"groups: []\n#" + strings.Repeat("x", maxSize), "larger than the 64 KiB limit"},
		"invalid utf8":       {"groups: []\n# \xff\n", "not valid UTF-8"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(c.doc))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Parse = %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestParseAllowsRecordWithSkipEnvs(t *testing.T) {
	f, err := Parse([]byte(rules(1, "      - {record: a:b, expr: up, labels: {configupdater_skip_envs: ' dev , qc'}}\n")))
	if err != nil {
		t.Fatal(err)
	}
	if r := f.Groups[0].Rules[0]; !reflect.DeepEqual(r.SkipEnvs, []string{"dev", "qc"}) || len(r.Labels) != 0 {
		t.Errorf("rule = %+v", r)
	}
}

// A file with no rules would delete every alert of the environment.
func TestParseRejectsNoRules(t *testing.T) {
	for _, doc := range []string{"groups: []\n", "groups:\n  - {name: g, interval: 1m, rules: []}\n", "groups:\n  - {name: g, interval: 1m}\n"} {
		if _, err := Parse([]byte(doc)); err == nil || err.Error() != "file has no rules" {
			t.Errorf("Parse(%q) = %v, want file has no rules", doc, err)
		}
	}
}

// configupdater_skip_envs doesn't count towards the label limit.
func TestParseLabelLimitWithoutSkipEnvs(t *testing.T) {
	labels := ""
	for i := 0; i < MaxLabels; i++ {
		labels += fmt.Sprintf("l%d: x, ", i)
	}
	if _, err := Parse([]byte(rules(1, "      - {alert: A, expr: up, labels: {"+labels+"configupdater_skip_envs: dev}}\n"))); err != nil {
		t.Errorf("Parse = %v, want %d labels plus the skip label accepted", err, MaxLabels)
	}
}
