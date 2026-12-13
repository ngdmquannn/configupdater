// Package validate applies the validation rules that need only an
// AppConfig: names, values, limits, reserved env names and credentials.
// Rules that need a ConfigUpdater or a base manifest live with the renderer.
package validate

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/ngdmquannn/configupdater/internal/appconfig"
)

// Violation is one broken rule.
type Violation struct {
	Environment string // "" for the defaults
	Workload    string // container name
	Key         string // flag, env or passthrough name; "" for the workload
	Rule        string // one of the Rule constants
	Message     string
}

// String formats v as "prod/api/checkout-v2: message", with "defaults" for
// an empty Environment and no key part for workload-level violations.
func (v Violation) String() string {
	env := cmp.Or(v.Environment, "defaults")
	if v.Key == "" {
		return fmt.Sprintf("%s/%s: %s", env, v.Workload, v.Message)
	}
	return fmt.Sprintf("%s/%s/%s: %s", env, v.Workload, v.Key, v.Message)
}

// AppConfig checks the defaults and every environment's merged result,
// sorted by environment, workload and key. A problem that comes from the
// defaults is reported once, for the defaults.
func AppConfig(c *appconfig.AppConfig) []Violation {
	var out []Violation
	seen := map[Violation]bool{}
	for _, env := range append([]string{""}, c.Environments()...) {
		merged := c.Merge(env)
		for _, name := range slices.Sorted(maps.Keys(merged)) {
			for _, v := range Workload(name, merged[name]) {
				if seen[v] {
					continue
				}
				seen[v] = true
				v.Environment = env
				out = append(out, v)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(c.Overrides[env])) {
			if _, ok := c.Workloads[name]; !ok {
				out = append(out, Violation{Environment: env, Workload: name, Rule: RuleUnknownWorkload,
					Message: "override for a container that is not in workloads"})
			}
		}
	}
	Sort(out)
	return out
}

// Workload checks one container's configuration. Environment is left empty.
func Workload(name string, w appconfig.WorkloadConfig) []Violation {
	var out []Violation
	check := func(entries map[string]string, rules []rule) {
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			for _, r := range rules {
				if f := r(key, entries[key]); f != nil {
					out = append(out, Violation{Workload: name, Key: key, Rule: f.rule, Message: f.message})
				}
			}
		}
	}
	check(w.Flags, flagRules)
	check(w.Env, envRules)
	passthrough := make(map[string]string, len(w.Passthrough))
	for _, p := range w.Passthrough {
		if _, dup := passthrough[p]; dup {
			out = append(out, Violation{Workload: name, Key: p, Rule: RuleName, Message: "passthrough lists this name twice"})
		}
		passthrough[p] = ""
	}
	check(passthrough, passthroughRules)

	if n := len(w.Flags) + len(w.Env) + len(w.Passthrough); n > MaxEntries {
		out = append(out, Violation{Workload: name, Rule: RuleLimit,
			Message: fmt.Sprintf("workload has %d entries; the limit is %d", n, MaxEntries)})
	}
	return out
}

// Sort orders violations by environment, workload, key, rule and message.
func Sort(vs []Violation) {
	slices.SortFunc(vs, func(a, b Violation) int {
		return cmp.Or(
			cmp.Compare(a.Environment, b.Environment),
			cmp.Compare(a.Workload, b.Workload),
			cmp.Compare(a.Key, b.Key),
			cmp.Compare(a.Rule, b.Rule),
			cmp.Compare(a.Message, b.Message),
		)
	})
}
