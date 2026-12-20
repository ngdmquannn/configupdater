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
		if got := Scope(c.expr, "api-dev"); got != c.want {
			t.Errorf("Scope(%q) = %q, want %q", c.expr, got, c.want)
		}
	}
}

func TestScopeCommentedExpr(t *testing.T) {
	got := Scope("up == 0 # a comment", "api-dev")
	if !strings.Contains(got, "# a comment\n) and on (namespace)") {
		t.Errorf("Scope = %q; the comment must end before the closing parenthesis", got)
	}
}

func TestRenderSkips(t *testing.T) {
	f := parseExample(t)
	dev := Render(testSpec(), "dev", f)
	if !reflect.DeepEqual(dev.Skipped, []string{"ApiSlowerThanBaseline"}) {
		t.Errorf("dev Skipped = %q", dev.Skipped)
	}
	if n := len(dev.Groups[1].Rules); n != 1 {
		t.Errorf("dev api-alerts has %d rules, want 1", n)
	}
	prod := Render(testSpec(), "prod", f)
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
	r := Render(testSpec(), "prod", parseExample(t))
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
	r := Render(testSpec(), "dev", f)
	if len(r.Groups) != 1 || r.Groups[0].Name != "api-alerts" {
		t.Errorf("groups = %+v, want only api-alerts", r.Groups)
	}
	if !reflect.DeepEqual(r.Skipped, []string{"api:request_latency_p95_ms", "ApiSlowerThanBaseline"}) {
		t.Errorf("Skipped = %q", r.Skipped)
	}
}
