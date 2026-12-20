package v1alpha1

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/ngdmquannn/configupdater/internal/names"
)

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
