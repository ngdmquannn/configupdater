// Package policy checks AppConfig names against the allow and deny globs a
// platform team sets in a ConfigUpdater.
package policy

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/appconfig"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

// list is one allow/deny pair and how its names are compared.
type list struct {
	field      string // for messages, e.g. "allowFlags"
	allow      []string
	deny       []string
	ignoreCase bool
}

// Check reports every name in w that the policy doesn't allow, sorted. Deny
// wins over allow, and an empty allow list allows nothing. Env names are
// matched case-insensitively. Passthrough names are checked against
// allowPassthrough only. In envMode (render.as: Env) flags are checked as
// env names.
func Check(p v1alpha1.Policy, workload string, w appconfig.WorkloadConfig, envMode bool) []validate.Violation {
	flags := list{"allowFlags", p.AllowFlags, p.DenyFlags, false}
	env := list{"allowEnv", p.AllowEnv, p.DenyEnv, true}
	passthrough := list{"allowPassthrough", p.AllowPassthrough, nil, false}
	if envMode {
		flags = env
	}

	var out []validate.Violation
	report := func(l list, names []string) {
		for _, name := range names {
			if msg := l.reject(name); msg != "" {
				out = append(out, validate.Violation{Workload: workload, Key: name, Rule: validate.RulePolicy, Message: msg})
			}
		}
	}
	report(flags, slices.Collect(maps.Keys(w.Flags)))
	report(env, slices.Collect(maps.Keys(w.Env)))
	report(passthrough, w.Passthrough)
	validate.Sort(out)
	return out
}

// reject returns why the list rejects name, or "" when it allows it. Deny
// globs also ignore case and treat "-" and "_" alike, because flag
// libraries such as pflag and Viper often normalise names that way; allow
// globs stay exact so they never allow more than written.
func (l list) reject(name string) string {
	switch {
	case matchesAny(l.deny, name, foldName):
		return "denied by the ConfigUpdater policy"
	case !matchesAny(l.allow, name, l.allowFold()):
		return "not allowed by " + l.field + " in the ConfigUpdater policy"
	}
	return ""
}

func (l list) allowFold() func(string) string {
	if l.ignoreCase {
		return strings.ToUpper
	}
	return func(s string) string { return s }
}

func foldName(s string) string {
	return strings.ReplaceAll(strings.ToUpper(s), "-", "_")
}

func matchesAny(globs []string, name string, fold func(string) string) bool {
	name = fold(name)
	for _, g := range globs {
		// Globs are validated when the ConfigUpdater is loaded.
		if ok, _ := path.Match(fold(g), name); ok {
			return true
		}
	}
	return false
}
