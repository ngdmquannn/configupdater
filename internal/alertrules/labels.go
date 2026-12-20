package alertrules

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/template/parse"
	"unicode"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
)

// labelProblems checks every label a rule declares. Deny wins over allow;
// severity on an alert needs no allow entry.
func labelProblems(a v1alpha1.Alerts, r Rule) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(r.Labels)) {
		_, set := a.Labels.Set[k]
		switch {
		case !labelNameRE.MatchString(k):
			out = append(out, fmt.Sprintf("label %q must match %s", k, labelNameRE))
		case v1alpha1.ReservedAlertLabel(k):
			out = append(out, fmt.Sprintf("label %s is reserved", k))
		case set:
			out = append(out, fmt.Sprintf("label %s is set by the platform", k))
		case matchesAny(a.Labels.Deny, k):
			out = append(out, fmt.Sprintf("label %s is denied by spec.alerts.labels.deny", k))
		case (r.Alert == "" || k != "severity") && !matchesAny(a.Labels.Allow, k):
			out = append(out, fmt.Sprintf("label %s is not in spec.alerts.labels.allow", k))
		case strings.Contains(r.Labels[k], "{{"):
			out = append(out, fmt.Sprintf("label %s must not contain {{", k))
		default:
			if msg := characters("label "+k, r.Labels[k], false); msg != "" {
				out = append(out, msg)
			}
		}
	}
	return out
}

// annotationProblems checks annotation names, characters and templates.
func annotationProblems(r Rule) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(r.Annotations)) {
		what := "annotation " + k
		if !labelNameRE.MatchString(k) {
			out = append(out, fmt.Sprintf("annotation %q must match %s", k, labelNameRE))
		} else if msg := characters(what, r.Annotations[k], true); msg != "" {
			out = append(out, msg)
		} else if err := checkTemplate(r.Annotations[k]); err != nil {
			out = append(out, fmt.Sprintf("%s: %v", what, err))
		}
	}
	return out
}

func matchesAny(globs []string, name string) bool {
	return slices.ContainsFunc(globs, func(g string) bool {
		ok, _ := path.Match(g, name)
		return ok
	})
}

// characters rejects Unicode format characters, which can hide text from
// a reviewer, and control characters other than newline and tab, which
// are allowed only where multiline is true.
func characters(what, s string, multiline bool) string {
	for _, r := range s {
		switch {
		case multiline && (r == '\n' || r == '\t'):
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			return fmt.Sprintf("%s contains a control character (%U)", what, r)
		case unicode.Is(unicode.Cf, r):
			return fmt.Sprintf("%s contains an invisible or formatting character (%U)", what, r)
		}
	}
	return ""
}

// templateDefs are the variables Prometheus defines before every
// annotation template.
const templateDefs = "{{$labels := .Labels}}{{$externalLabels := .ExternalLabels}}{{$externalURL := .ExternalURL}}{{$value := .Value}}"

// templateFuncs are the functions an annotation may call: Prometheus's
// template functions without query and tmpl, and Go's builtins without
// call. The parser only checks that a name is present.
var templateFuncs = func() map[string]any {
	m := map[string]any{}
	for _, name := range strings.Fields(`humanize humanize1024 humanizeDuration humanizePercentage humanizeTimestamp
		toTime title toUpper toLower match reReplaceAll safeHtml label value sortByLabel first strvalue args
		pathPrefix externalURL graphLink tableLink parseDuration stripPort stripDomain now
		and or not len index slice print printf println eq ne lt le gt ge html js urlquery`) {
		m[name] = true
	}
	return m
}()

var templateErrorPrefix = regexp.MustCompile(`^template: [^:]*:[0-9]+:( [0-9]+:)? ?`)

// checkTemplate parses an annotation as Prometheus would and rejects
// syntax errors and functions outside templateFuncs, such as query, which
// would run PromQL with Prometheus's own access whenever the alert fires.
func checkTemplate(text string) error {
	if _, err := parse.Parse("annotation", templateDefs+text, "{{", "}}", templateFuncs); err != nil {
		return fmt.Errorf("%s", templateErrorPrefix.ReplaceAllString(err.Error(), ""))
	}
	return nil
}
