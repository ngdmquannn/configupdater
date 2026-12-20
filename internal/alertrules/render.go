package alertrules

import (
	"maps"
	"slices"
	"strings"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
)

// Result is a rule file rendered for one environment.
type Result struct {
	// Groups hold the scoped rules; a group left with no rules is dropped.
	Groups []Group
	// Skipped names the rules left out because they skip the environment,
	// in file order.
	Skipped []string
}

// Render returns the rules of f for env: rules that skip env are left out,
// every expression is limited to spec.alerts.namespace with Scope, alerting
// rules get the labels spec.alerts.labels.set sets, and every group gets
// spec.alerts.limit. Labels on recording rules would change the identity of
// the series they write, so they get none. Call Check first: Scope relies
// on its expression checks. f is not changed.
func Render(a v1alpha1.Alerts, env string, f *File) Result {
	var res Result
	for _, g := range f.Groups {
		out := Group{Name: g.Name, Interval: g.Interval, Limit: a.Limit, Line: g.Line}
		for _, r := range g.Rules {
			if slices.Contains(r.SkipEnvs, env) {
				res.Skipped = append(res.Skipped, r.Name())
				continue
			}
			r.Expr = Scope(r.Expr, a.Namespace)
			r.Labels = maps.Clone(r.Labels)
			r.Annotations = maps.Clone(r.Annotations)
			r.SkipEnvs = nil
			if r.Alert != "" && len(a.Labels.Set) > 0 {
				if r.Labels == nil {
					r.Labels = map[string]string{}
				}
				for k, v := range a.Labels.Set {
					r.Labels[k] = v.Value
				}
			}
			out.Rules = append(out.Rules, r)
		}
		if len(out.Rules) > 0 {
			res.Groups = append(res.Groups, out)
		}
	}
	return res
}

// Scope limits what expr returns to series whose namespace label is
// namespace. It wraps the text without parsing it:
//
//	(
//	<expr>
//	) and on (namespace) label_replace(vector(1), "namespace", "<namespace>", "", "")
//
// The newline before ")" ends a trailing comment in expr. namespace is a
// DNS-1123 label, so it can't close the string it sits in. expr must have
// balanced parentheses, which Check makes sure of.
func Scope(expr, namespace string) string {
	return "(\n" + strings.TrimSpace(expr) + "\n) and on (namespace) label_replace(vector(1), \"namespace\", \"" + namespace + "\", \"\", \"\")"
}
