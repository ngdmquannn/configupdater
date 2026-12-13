// Package validate applies the validation rules that need only an
// AppConfig: names, values, limits, reserved env names and credentials.
// Rules that need a ConfigUpdater or a base manifest live with the renderer.
package validate

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"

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
// Names with characters outside printable ASCII are quoted, so a crafted
// key can't add lines or terminal escapes to the output.
func (v Violation) String() string {
	env := display(cmp.Or(v.Environment, "defaults"))
	if v.Key == "" {
		return fmt.Sprintf("%s/%s: %s", env, display(v.Workload), v.Message)
	}
	return fmt.Sprintf("%s/%s/%s: %s", env, display(v.Workload), display(v.Key), v.Message)
}

// display returns s, or s quoted when it has anything but printable ASCII.
func display(s string) string {
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			return strconv.Quote(s)
		}
	}
	return s
}

// AppConfig checks the defaults and the given environments (all of them when
// none are given). See EachEnvironment for how results are reported.
func AppConfig(c *appconfig.AppConfig, envs ...string) []Violation {
	return EachEnvironment(c, envs, func(env string, merged map[string]appconfig.WorkloadConfig) []Violation {
		var out []Violation
		for _, name := range slices.Sorted(maps.Keys(merged)) {
			out = append(out, Workload(name, merged[name])...)
		}
		for _, name := range slices.Sorted(maps.Keys(c.Overrides[env])) {
			if _, ok := c.Workloads[name]; !ok {
				out = append(out, Violation{Workload: name, Rule: RuleUnknownWorkload,
					Message: "override for a container that is not in workloads"})
			}
		}
		return out
	})
}

// CheckFunc checks the merged configuration of one environment ("" for the
// defaults). It leaves Violation.Environment empty.
type CheckFunc func(env string, merged map[string]appconfig.WorkloadConfig) []Violation

// EachEnvironment runs check on the defaults and on each of envs (every
// environment with overrides when envs is empty). It sets each violation's
// Environment, drops repeats of a problem already reported for the
// defaults, and returns the result sorted.
func EachEnvironment(c *appconfig.AppConfig, envs []string, check CheckFunc) []Violation {
	if len(envs) == 0 {
		envs = c.Environments()
	}
	var out []Violation
	inDefaults := map[Violation]bool{}
	for _, env := range append([]string{""}, envs...) {
		for _, v := range check(env, c.Merge(env)) {
			if env == "" {
				inDefaults[v] = true
			} else if inDefaults[v] {
				continue
			}
			v.Environment = env
			out = append(out, v)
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
		if _, flag := w.Flags[p]; flag {
			out = append(out, Violation{Workload: name, Key: p, Rule: RuleName, Message: "set under both flags and passthrough; keep one of them"})
		}
		passthrough[p] = ""
	}
	check(passthrough, passthroughRules)

	for _, key := range slices.Sorted(maps.Keys(w.Env)) {
		if _, ok := passthrough[key]; ok {
			out = append(out, Violation{Workload: name, Key: key, Rule: RuleEnvCollision,
				Message: "env name is also listed under passthrough; keep one of them"})
		}
	}
	if n := len(w.Flags) + len(w.Env) + len(w.Passthrough); n > appconfig.MaxEntries {
		out = append(out, Violation{Workload: name, Rule: RuleLimit,
			Message: fmt.Sprintf("workload has %d entries; the limit is %d", n, appconfig.MaxEntries)})
	}
	return out
}

// EnvEntry applies the env name and value rules to one entry. The renderer
// uses it for flags rendered with render.as: Env.
func EnvEntry(workload, name, value string) []Violation {
	var out []Violation
	for _, r := range envRules {
		if f := r(name, value); f != nil {
			out = append(out, Violation{Workload: workload, Key: name, Rule: f.rule, Message: f.message})
		}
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
