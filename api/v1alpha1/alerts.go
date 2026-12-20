package v1alpha1

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ngdmquannn/configupdater/internal/names"
)

// Defaults for spec.alerts. DefaultMinInterval is the shortest group
// interval, DefaultMaxRange the longest range or subquery an expression may
// select, and DefaultLimit the most alerts or series one rule may produce.
const (
	DefaultMinInterval = "30s"
	DefaultMaxRange    = "7d"
	DefaultLimit       = 100
	maxLimit           = 10000
)

// Alerts says how to render developer alert rules into one PrometheusRule
// for this environment.
type Alerts struct {
	// Path is the directory in the GitOps repository that gets app-alerts/.
	Path string `json:"path"`
	// Namespace is the environment's namespace; every rule's result is
	// limited to series with this namespace label.
	Namespace string `json:"namespace"`
	// Environments lists every environment a rule may skip by name.
	Environments []string `json:"environments"`
	// Severities lists the values the severity label of an alert may take.
	Severities []string `json:"severities"`
	// RecordPrefix starts every recorded metric name, such as "api:", so
	// one application's recording rules can't overwrite another's series.
	RecordPrefix string      `json:"recordPrefix"`
	MinInterval  string      `json:"minInterval,omitempty"`
	MaxRange     string      `json:"maxRange,omitempty"`
	Limit        int         `json:"limit,omitempty"`
	Rule         RuleObject  `json:"rule"`
	Labels       AlertLabels `json:"labels,omitempty"`
}

// RuleObject is the PrometheusRule object to write.
type RuleObject struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Labels    map[string]string `json:"labels,omitempty"`
}

// AlertLabels lists the labels the platform sets on every alert and the
// labels a rule file may declare, as globs. Deny wins over allow.
type AlertLabels struct {
	Set   map[string]SetLabel `json:"set,omitempty"`
	Allow []string            `json:"allow,omitempty"`
	Deny  []string            `json:"deny,omitempty"`
}

// SetLabel is a label value set on every alert, with the reason for it.
type SetLabel struct {
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

var (
	// promLabelRE is the classic Prometheus label name syntax.
	promLabelRE = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	recordRE    = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
	severityRE  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,63}$`)
	kubeNameRE  = regexp.MustCompile(`^[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$`)
	kubeValueRE = regexp.MustCompile(`^([A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?)?$`)
)

const (
	maxSetValue  = 1 << 10 // bytes, the limit on every label value
	globMetaRune = "*?[\\"
)

// ReservedAlertLabel reports whether name is a label no rule file and no
// spec.alerts.labels.set entry may declare: Prometheus internals, the label
// the scope relies on, the alert name and ConfigUpdater's own labels.
func ReservedAlertLabel(name string) bool {
	return strings.HasPrefix(name, "__") || strings.HasPrefix(name, "configupdater_") || name == "namespace" || name == "alertname"
}

// problems checks spec.alerts for the environment env.
func (a *Alerts) problems(env string) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, "spec.alerts."+fmt.Sprintf(format, args...)) }
	switch {
	case a.Path == "":
		add("path is required")
	case path.IsAbs(a.Path) || slices.Contains(strings.Split(a.Path, "/"), ".."):
		add("path must be relative and must not contain ..")
	case strings.ContainsAny(a.Path, globMetaRune):
		add("path must not be a glob")
	case path.Clean(a.Path) != a.Path:
		// render-alerts compares it with the directory it finds.
		add("path %q must be written as %q", a.Path, path.Clean(a.Path))
	}
	for what, name := range map[string]string{"namespace": a.Namespace, "rule.namespace": a.Rule.Namespace} {
		if err := names.Label("spec.alerts."+what, name); err != nil {
			out = append(out, err.Error())
		}
	}
	if err := names.Subdomain("spec.alerts.rule", a.Rule.Name); err != nil {
		out = append(out, err.Error())
	}
	if !slices.Contains(a.Environments, env) {
		add("environments must contain spec.environment %q", env)
	}
	seen := map[string]bool{}
	for _, e := range a.Environments {
		if err := names.Label("spec.alerts.environments", e); err != nil {
			out = append(out, err.Error())
		} else if seen[e] {
			add("environments lists %q twice", e)
		}
		seen[e] = true
	}
	if len(a.Severities) == 0 {
		add("severities needs at least one severity")
	}
	for _, s := range a.Severities {
		if !severityRE.MatchString(s) {
			add("severities: %q must match %s", s, severityRE)
		}
	}
	switch {
	case a.RecordPrefix == "":
		add("recordPrefix is required")
	case !strings.Contains(a.RecordPrefix, ":"):
		add("recordPrefix %q must contain \":\", such as \"api:\"", a.RecordPrefix)
	case !recordRE.MatchString(a.RecordPrefix):
		add("recordPrefix %q must match %s", a.RecordPrefix, recordRE)
	}
	for field, d := range map[string]string{"minInterval": a.MinInterval, "maxRange": a.MaxRange} {
		if _, err := ParseDuration(d); err != nil {
			add("%s: %v", field, err)
		}
	}
	if a.Limit < 1 || a.Limit > maxLimit {
		add("limit must be between 1 and %d", maxLimit)
	}
	out = append(out, a.Rule.labelProblems()...)
	return append(out, a.Labels.problems()...)
}
