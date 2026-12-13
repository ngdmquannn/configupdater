// Package render turns one workload's merged configuration into container
// arguments or env entries, following the ConfigUpdater's render settings.
package render

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/appconfig"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

// Output is what gets added to one container.
type Output struct {
	Args []string
	Env  []EnvVar
}

// EnvVar is one env entry.
type EnvVar struct{ Name, Value string }

// entry is one flag or passthrough name with the value it renders to.
type entry struct{ name, value string }

// Workload renders w. In Args mode, flags and passthrough names are sorted
// by name together and expanded with r.ArgTemplate; passthrough renders the
// value $(NAME). In Env mode, flags become env entries checked with the env
// rules, and passthrough is rejected because NAME=$(NAME) would reference
// itself. Env entries are always sorted by name.
func Workload(r v1alpha1.Render, workload string, w appconfig.WorkloadConfig) (Output, []validate.Violation) {
	var out Output
	var vs []validate.Violation
	env := maps.Clone(w.Env)

	if r.As == v1alpha1.RenderEnv {
		for _, name := range slices.Sorted(maps.Keys(w.Flags)) {
			vs = append(vs, validate.EnvEntry(workload, name, w.Flags[name])...)
			if _, dup := env[name]; dup {
				vs = append(vs, violation(workload, name, validate.RuleEnvCollision, "set under both flags and env"))
			}
			if env == nil {
				env = map[string]string{}
			}
			env[name] = w.Flags[name]
		}
		for _, name := range w.Passthrough {
			vs = append(vs, violation(workload, name, validate.RulePassthrough,
				"passthrough is not allowed with render.as: Env; project the secret with envFrom instead"))
		}
	} else {
		entries := make([]entry, 0, len(w.Flags)+len(w.Passthrough))
		for name, value := range w.Flags {
			entries = append(entries, entry{name, value})
		}
		for _, name := range w.Passthrough {
			entries = append(entries, entry{name, "$(" + name + ")"})
		}
		slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.name, b.name) })
		ownToken := valueStartsToken(r.ArgTemplate)
		for _, e := range entries {
			if ownToken && strings.HasPrefix(e.value, "-") {
				vs = append(vs, violation(workload, e.name, validate.RuleValue,
					"value starts with \"-\" and would be read as a separate flag with this argTemplate"))
			}
			out.Args = append(out.Args, expand(r.ArgTemplate, e)...)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(env)) {
		out.Env = append(out.Env, EnvVar{name, env[name]})
	}
	validate.Sort(vs)
	return out, vs
}

// valueStartsToken reports whether a template token starts with {value}, so
// a value starting with "-" would reach the program as its own flag.
func valueStartsToken(tmpl []string) bool {
	for _, tok := range tmpl {
		if strings.HasPrefix(tok, "{value}") {
			return true
		}
	}
	return false
}

// expand fills {name} and {value} into every template token.
func expand(tmpl []string, e entry) []string {
	r := strings.NewReplacer("{name}", e.name, "{value}", e.value)
	out := make([]string, len(tmpl))
	for i, tok := range tmpl {
		out[i] = r.Replace(tok)
	}
	return out
}

func violation(workload, key, rule, msg string) validate.Violation {
	return validate.Violation{Workload: workload, Key: key, Rule: rule, Message: msg}
}
