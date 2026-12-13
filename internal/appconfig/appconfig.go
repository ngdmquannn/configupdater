// Package appconfig parses app-config.yaml, the file application developers
// own, and merges its per-environment overrides.
package appconfig

// APIVersion and Kind identify an AppConfig file.
const (
	APIVersion = "configupdater.ngdmquannn.github.io/v1alpha1"
	Kind       = "AppConfig"
)

// Limits on one app-config.yaml. maxSize and MaxEntries come from the
// proposal; the workload and environment caps bound the cost of checking
// every merged environment.
const (
	maxSize         = 64 << 10 // bytes
	MaxEntries      = 64       // flags, env and passthrough per workload
	MaxWorkloads    = 64
	MaxEnvironments = 64
)

// AppConfig is a parsed app-config.yaml.
type AppConfig struct {
	// Workloads holds the defaults, keyed by container name.
	Workloads map[string]WorkloadConfig
	// Overrides holds per-environment values: environment, then container.
	Overrides map[string]map[string]WorkloadConfig
}

// WorkloadConfig is the configuration of one container. Values keep their
// source text, so `on` stays "on" and `5000` stays "5000".
type WorkloadConfig struct {
	Flags       map[string]string
	Env         map[string]string
	Passthrough []string
}
