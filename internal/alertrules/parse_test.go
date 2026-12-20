package alertrules

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func readExample(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/alert-rules.yaml")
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

func TestParseAllowsRecordWithSkipEnvs(t *testing.T) {
	f, err := Parse([]byte(rules(1, "      - {record: a:b, expr: up, labels: {configupdater_skip_envs: ' dev , qc'}}\n")))
	if err != nil {
		t.Fatal(err)
	}
	if r := f.Groups[0].Rules[0]; !reflect.DeepEqual(r.SkipEnvs, []string{"dev", "qc"}) || len(r.Labels) != 0 {
		t.Errorf("rule = %+v", r)
	}
}
