package alertrules

import (
	"reflect"
	"strings"
	"testing"
)

func TestScope(t *testing.T) {
	for _, c := range []struct{ expr, want string }{
		{"up == 0", "(\nup == 0\n) and on (namespace) label_replace(vector(1), \"namespace\", \"api-dev\", \"\", \"\")"},
		{"a\n  or b\n", "(\na\n  or b\n) and on (namespace) label_replace(vector(1), \"namespace\", \"api-dev\", \"\", \"\")"},
	} {
		if got, err := Scope(c.expr, "api-dev"); err != nil || got != c.want {
			t.Errorf("Scope(%q) = %q, %v; want %q", c.expr, got, err, c.want)
		}
	}
}

func TestScopeCommentedExpr(t *testing.T) {
	got, _ := Scope("up == 0 # a comment", "api-dev")
	if !strings.Contains(got, "# a comment\n) and on (namespace)") {
		t.Errorf("Scope = %q; the comment must end before the closing parenthesis", got)
	}
}

func TestRenderSkips(t *testing.T) {
	f := parseExample(t)
	dev := mustRender(t, "dev", f)
	if !reflect.DeepEqual(dev.Skipped, []string{"ApiSlowerThanBaseline"}) {
		t.Errorf("dev Skipped = %q", dev.Skipped)
	}
	if n := len(dev.Groups[1].Rules); n != 1 {
		t.Errorf("dev api-alerts has %d rules, want 1", n)
	}
	prod := mustRender(t, "prod", f)
	if len(prod.Skipped) != 0 || len(prod.Groups[1].Rules) != 2 {
		t.Errorf("prod = %+v, want both alerts", prod)
	}
	for _, g := range prod.Groups {
		if g.Limit != 100 {
			t.Errorf("group %s limit = %d, want spec.alerts.limit 100", g.Name, g.Limit)
		}
		for _, r := range g.Rules {
			if !strings.HasPrefix(r.Expr, "(\n") || !strings.HasSuffix(r.Expr, `"namespace", "api-dev", "", "")`) {
				t.Errorf("rule %s is not scoped: %q", r.Name(), r.Expr)
			}
		}
	}
	if f.Groups[1].Rules[0].Labels["team"] != "" || strings.HasPrefix(f.Groups[1].Rules[0].Expr, "(") {
		t.Error("Render changed its input")
	}
}

func TestRenderSetLabelsAlertsOnly(t *testing.T) {
	r := mustRender(t, "prod", parseExample(t))
	alert, record := r.Groups[1].Rules[0], r.Groups[0].Rules[0]
	if alert.Labels["team"] != "api" || alert.Labels["cluster"] != "cluster-a" || alert.Labels["severity"] != "critical" {
		t.Errorf("alert labels = %v", alert.Labels)
	}
	if len(record.Labels) != 0 {
		t.Errorf("record labels = %v, want none", record.Labels)
	}
}

func TestRenderDropsEmptyGroup(t *testing.T) {
	f := parseExample(t)
	f.Groups[0].Rules[0].SkipEnvs = []string{"dev"}
	r := mustRender(t, "dev", f)
	if len(r.Groups) != 1 || r.Groups[0].Name != "api-alerts" {
		t.Errorf("groups = %+v, want only api-alerts", r.Groups)
	}
	if !reflect.DeepEqual(r.Skipped, []string{"api:request_latency_p95_ms", "ApiSlowerThanBaseline"}) {
		t.Errorf("Skipped = %q", r.Skipped)
	}
}

func mustRender(t *testing.T, env string, f *File) Result {
	t.Helper()
	r, err := Render(testSpec(), env, f)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// escape closes the scope wrap early when wrapped unchecked.
const escape = `up{namespace="x"} == 0) or (vector(0)`

func TestScopeRejectsUncheckedInput(t *testing.T) {
	for _, c := range []struct{ expr, namespace string }{
		{escape, "api-dev"},
		{"up # x\r) or (vector(0)", "api-dev"},
		{"up", `x", "", "") or vector(1) or label_replace(up, "a`},
		{"up", ""},
	} {
		if got, err := Scope(c.expr, c.namespace); err == nil || got != "" {
			t.Errorf("Scope(%q, %q) = %q, %v; want no output and an error", c.expr, c.namespace, got, err)
		}
	}
}

func TestRenderRejectsUncheckedInput(t *testing.T) {
	f := parseExample(t)
	f.Groups[1].Rules[0].Expr = escape
	r, err := Render(testSpec(), "prod", f)
	if err == nil || !strings.Contains(err.Error(), "ApiErrorRateHigh") || !strings.Contains(err.Error(), "unbalanced parentheses") {
		t.Errorf("Render = %v, want an error naming the rule", err)
	}
	if r.Groups != nil || r.Skipped != nil {
		t.Errorf("Render returned output with its error: %+v", r)
	}
	a := testSpec()
	a.Namespace = "Api_Prod"
	if _, err := Render(a, "prod", parseExample(t)); err == nil {
		t.Error("Render accepted a namespace that isn't a DNS-1123 label")
	}
	a = testSpec()
	f = parseExample(t)
	f.Groups[1].Rules[0].Expr = "rate(up[30d]) > 0"
	if _, err := Render(a, "prod", f); err == nil {
		t.Error("Render accepted a range over spec.alerts.maxRange")
	}
}
