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

// reject returns why the list rejects name, or "" when it allows it.
func (l list) reject(name string) string {
	switch {
	case l.matchesAny(l.deny, name):
		return "denied by the ConfigUpdater policy"
	case !l.matchesAny(l.allow, name):
		return "not allowed by " + l.field + " in the ConfigUpdater policy"
	}
	return ""
}

func (l list) matchesAny(globs []string, name string) bool {
	if l.ignoreCase {
		name = strings.ToUpper(name)
	}
	for _, g := range globs {
		if l.ignoreCase {
			g = strings.ToUpper(g)
		}
		// Globs are validated when the ConfigUpdater is loaded.
		if ok, _ := path.Match(g, name); ok {
			return true
		}
	}
	return false
}
