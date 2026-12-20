// Package alertrules reads a developer's Prometheus rule file, checks it
// against spec.alerts and renders it into one PrometheusRule for one
// environment, with every expression limited to that environment's
// namespace. It checks the YAML only: PromQL is left to promtool.
package alertrules

// Dir is the directory render-alerts writes under spec.alerts.path.
const Dir = "app-alerts"

// SkipEnvsLabel lists, comma separated, the environments a rule is left
// out of. Parse moves it to Rule.SkipEnvs, so it never reaches the output.
const SkipEnvsLabel = "configupdater_skip_envs"

// Limits on one rule file and its output.
const (
	maxSize        = 64 << 10 // bytes per rule file
	MaxGroups      = 32
	MaxRules       = 128     // across all groups
	maxExpr        = 4 << 10 // bytes per expression
	maxValue       = 1 << 10 // bytes per label or annotation value
	MaxLabels      = 16      // per rule
	MaxAnnotations = 16      // per rule
)

// File is a parsed rule file.
type File struct {
	Groups []Group
}

// Group is one rule group. Line is where it starts in the file. Limit is
// zero in a parsed file; Render sets it from spec.alerts.limit.
type Group struct {
	Name     string
	Interval string
	Limit    int
	Rules    []Rule
	Line     int
}

// Rule is an alerting rule (Alert set) or a recording rule (Record set).
// Labels never hold SkipEnvsLabel.
type Rule struct {
	Alert         string
	Record        string
	Expr          string
	For           string
	KeepFiringFor string
	Labels        map[string]string
	Annotations   map[string]string
	SkipEnvs      []string
	Line          int
}

// Name returns the alert name or the recorded metric name.
func (r Rule) Name() string {
	if r.Alert != "" {
		return r.Alert
	}
	return r.Record
}
