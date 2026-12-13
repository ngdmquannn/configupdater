package appconfig

import (
	"maps"
	"slices"
)

// Merge returns the configuration for one environment: the defaults with
// overrides[environment] merged key by key. A passthrough list in an
// override replaces the default list. Overrides for containers that are not
// in Workloads are ignored. Merge("") returns a copy of the defaults.
func (c *AppConfig) Merge(environment string) map[string]WorkloadConfig {
	over := c.Overrides[environment]
	out := make(map[string]WorkloadConfig, len(c.Workloads))
	for name, base := range c.Workloads {
		o := over[name]
		w := WorkloadConfig{
			Flags:       mergeMap(base.Flags, o.Flags),
			Env:         mergeMap(base.Env, o.Env),
			Passthrough: base.Passthrough,
		}
		if o.Passthrough != nil {
			w.Passthrough = o.Passthrough
		}
		w.Passthrough = slices.Clone(w.Passthrough)
		out[name] = w
	}
	return out
}

// Environments returns the environments that have overrides, sorted.
func (c *AppConfig) Environments() []string {
	return slices.Sorted(maps.Keys(c.Overrides))
}

// mergeMap returns a new map with over copied on top of base, or nil when
// both are nil.
func mergeMap(base, over map[string]string) map[string]string {
	out := maps.Clone(base)
	if len(over) > 0 {
		if out == nil {
			out = make(map[string]string, len(over))
		}
		maps.Copy(out, over)
	}
	return out
}
