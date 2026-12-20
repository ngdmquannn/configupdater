package alertrules

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

var (
	groupNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._:-]{0,127}$`)
	alertNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	recordRE    = regexp.MustCompile(`^[A-Za-z_:][A-Za-z0-9_:]*$`)
	labelNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// prometheusSeries are the series Prometheus writes itself for alerts.
var prometheusSeries = []string{"ALERTS", "ALERTS_FOR_STATE"}

// Check applies the rules of spec.alerts to a parsed file. Each violation
// names the group as its Workload and the rule as its Key, and leaves
// Environment empty for the caller to fill in.
func Check(a v1alpha1.Alerts, f *File) []validate.Violation {
	var out []validate.Violation
	seen := map[string]bool{}
	for _, g := range f.Groups {
		add := func(key, format string, args ...any) {
			out = append(out, validate.Violation{Workload: g.Name, Key: key, Rule: validate.RuleAlertPolicy, Message: fmt.Sprintf(format, args...)})
		}
		if !groupNameRE.MatchString(g.Name) {
			add("", "group name must match %s", groupNameRE)
		} else if seen[g.Name] {
			add("", "group name appears more than once")
		}
		seen[g.Name] = true
		checkInterval(a, g.Interval, add)
		for _, r := range g.Rules {
			for _, msg := range ruleProblems(a, r) {
				add(r.Name(), "%s", msg)
			}
		}
	}
	return out
}

func checkInterval(a v1alpha1.Alerts, interval string, add func(key, format string, args ...any)) {
	if interval == "" {
		add("", "interval is required")
		return
	}
	d, err := v1alpha1.ParseDuration(interval)
	if err != nil {
		add("", "interval: %v", err)
		return
	}
	if limit, err := v1alpha1.ParseDuration(a.MinInterval); err == nil && d < limit {
		add("", "interval %s is below the %s minimum", interval, a.MinInterval)
	}
}

// ruleProblems returns what is wrong with one rule, as messages.
func ruleProblems(a v1alpha1.Alerts, r Rule) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	switch {
	case slices.Contains(prometheusSeries, r.Name()):
		add("%s name %q is reserved by Prometheus", kind(r), r.Name())
	case r.Alert != "" && !alertNameRE.MatchString(r.Alert):
		add("alert name must match %s", alertNameRE)
	case r.Record != "" && !recordRE.MatchString(r.Record):
		add("record name must match %s", recordRE)
	case r.Record != "" && !strings.HasPrefix(r.Record, a.RecordPrefix):
		add("record must start with spec.alerts.recordPrefix %q", a.RecordPrefix)
	}
	for field, d := range map[string]string{"for": r.For, "keep_firing_for": r.KeepFiringFor} {
		if _, err := v1alpha1.ParseDuration(d); d != "" && err != nil {
			add("%s: %v", field, err)
		}
	}
	if msg := characters("expr", r.Expr, true); msg != "" {
		add("%s", msg)
	} else if err := checkExpr(r.Expr, a.MaxRange); err != nil {
		add("%v", err)
	}
	if r.Alert != "" {
		switch sev, ok := r.Labels["severity"]; {
		case !ok:
			add("severity label is required")
		case !slices.Contains(a.Severities, sev):
			add("severity %q is not one of %s", sev, strings.Join(a.Severities, ", "))
		}
		if strings.TrimSpace(r.Annotations["summary"]) == "" {
			add("annotations.summary is required")
		}
	}
	out = append(out, labelProblems(a, r)...)
	out = append(out, annotationProblems(r)...)
	return append(out, skipProblems(a, r)...)
}

func kind(r Rule) string {
	if r.Alert != "" {
		return "alert"
	}
	return "record"
}

// skipProblems checks the environments a rule skips.
func skipProblems(a v1alpha1.Alerts, r Rule) []string {
	var out []string
	seen := map[string]bool{}
	for _, env := range r.SkipEnvs {
		switch {
		case !slices.Contains(a.Environments, env):
			out = append(out, fmt.Sprintf("%s names unknown environment %q", SkipEnvsLabel, env))
		case seen[env]:
			out = append(out, fmt.Sprintf("%s names %q twice", SkipEnvsLabel, env))
		}
		seen[env] = true
	}
	if len(a.Environments) > 0 && !slices.ContainsFunc(a.Environments, func(e string) bool { return !seen[e] }) {
		out = append(out, "the rule skips every environment; delete it instead")
	}
	return out
}
