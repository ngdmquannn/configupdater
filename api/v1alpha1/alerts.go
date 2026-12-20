package v1alpha1

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/ngdmquannn/configupdater/internal/names"
)

// DefaultMinInterval is the shortest group interval a rule file may set
// when spec.alerts.minInterval is empty.
const DefaultMinInterval = "30s"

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
	Severities  []string    `json:"severities"`
	MinInterval string      `json:"minInterval,omitempty"`
	Rule        RuleObject  `json:"rule"`
	Labels      AlertLabels `json:"labels,omitempty"`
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
	if _, err := ParseDuration(a.MinInterval); err != nil {
		add("minInterval: %v", err)
	}
	out = append(out, a.Rule.labelProblems()...)
	return append(out, a.Labels.problems()...)
}

func (r RuleObject) labelProblems() []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(r.Labels)) {
		prefix, name, found := strings.Cut(k, "/")
		if !found {
			prefix, name = "", k
		}
		if !kubeNameRE.MatchString(name) || (found && names.Subdomain("", prefix) != nil) {
			out = append(out, fmt.Sprintf("spec.alerts.rule.labels: key %q is not a Kubernetes label key", k))
		} else if !kubeValueRE.MatchString(r.Labels[k]) {
			out = append(out, fmt.Sprintf("spec.alerts.rule.labels.%s: value %q is not a Kubernetes label value", k, r.Labels[k]))
		}
	}
	return out
}

func (l AlertLabels) problems() []string {
	var out []string
	add := func(format string, args ...any) {
		out = append(out, "spec.alerts.labels."+fmt.Sprintf(format, args...))
	}
	for _, k := range slices.Sorted(maps.Keys(l.Set)) {
		v := l.Set[k]
		switch {
		case ReservedAlertLabel(k):
			add("set: %q is reserved", k)
			continue
		case !promLabelRE.MatchString(k):
			add("set: %q must be a label name matching %s", k, promLabelRE)
			continue
		}
		switch {
		case v.Value == "":
			add("set.%s.value is required", k)
		case strings.Contains(v.Value, "{{"):
			add("set.%s.value must not contain {{", k)
		case len(v.Value) > maxSetValue || strings.IndexFunc(v.Value, invisible) >= 0:
			add("set.%s.value must be one line of at most %d bytes", k, maxSetValue)
		}
		if strings.TrimSpace(v.Reason) == "" {
			add("set.%s.reason is required", k)
		}
	}
	for field, globs := range map[string][]string{"allow": l.Allow, "deny": l.Deny} {
		for _, g := range globs {
			if !validGlob(g) {
				add("%s: invalid glob %q", field, g)
			}
		}
	}
	return out
}

// invisible reports control and Unicode format characters, which would
// hide text from a reviewer or break a line in the output.
func invisible(r rune) bool {
	return r < 0x20 || r == 0x7f || unicode.Is(unicode.Cf, r)
}
