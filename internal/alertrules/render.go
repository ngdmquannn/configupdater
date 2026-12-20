package alertrules

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/names"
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
// the series they write, so they get none. Render doesn't trust its caller
// to have run Check: an expression the lexer rejects, or a namespace that
// isn't a DNS-1123 label, is an error and nothing is returned. f is not
// changed.
func Render(a v1alpha1.Alerts, env string, f *File) (Result, error) {
	var res Result
	for _, g := range f.Groups {
		out := Group{Name: g.Name, Interval: g.Interval, Limit: a.Limit, Line: g.Line}
		for _, r := range g.Rules {
			if slices.Contains(r.SkipEnvs, env) {
				res.Skipped = append(res.Skipped, r.Name())
				continue
			}
			scoped, err := scopeChecked(r.Expr, a)
			if err != nil {
				return Result{}, fmt.Errorf("group %q, rule %q: %w", g.Name, r.Name(), err)
			}
			r.Expr = scoped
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
	return res, nil
}

// scopeChecked applies the range limits of spec.alerts, then Scope.
func scopeChecked(expr string, a v1alpha1.Alerts) (string, error) {
	if err := checkExpr(expr, a.MaxRange); err != nil {
		return "", err
	}
	return Scope(expr, a.Namespace)
}

// Scope limits what expr returns to series whose namespace label is
// namespace. It wraps the text without parsing it:
//
//	(
//	<expr>
//	) and on (namespace) label_replace(vector(1), "namespace", "<namespace>", "", "")
//
// The newline before ")" ends a trailing comment in expr. Scope refuses a
// namespace that isn't a DNS-1123 label, which could close the string it
// sits in, and an expr the lexer rejects, whose brackets could close the
// wrap early. It returns no text with an error.
func Scope(expr, namespace string) (string, error) {
	if err := names.Label("scope namespace", namespace); err != nil {
		return "", err
	}
	if err := lexExpr(expr, nil); err != nil {
		return "", err
	}
	return "(\n" + strings.TrimSpace(expr) + "\n) and on (namespace) label_replace(vector(1), \"namespace\", \"" + namespace + "\", \"\", \"\")", nil
}
