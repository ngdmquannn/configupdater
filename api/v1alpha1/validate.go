package v1alpha1

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ngdmquannn/configupdater/internal/names"
)

var workloadKinds = []string{"Deployment", "StatefulSet", "DaemonSet", "Rollout", "Job", "CronJob"}

// WorkloadKinds returns the kinds a target's workloads may select.
func WorkloadKinds() []string { return slices.Clone(workloadKinds) }

// Validate checks the spec rules from the proposal's API section. The error
// has one line per problem.
func (cu *ConfigUpdater) Validate() error {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	s := &cu.Spec

	for _, err := range []error{
		names.Subdomain("metadata", cu.Metadata.Name),
		names.Label("spec.environment", s.Environment),
	} {
		if err != nil {
			add("%v", err)
		}
	}
	if re, err := regexp.Compile(s.Source.TagPattern); err != nil {
		add("spec.source.tagPattern: %v", err)
	} else if re.SubexpIndex("seq") < 0 {
		add("spec.source.tagPattern needs a named group seq")
	}
	switch s.WriteBack.Mode {
	case "Direct":
	case "PullRequest":
		if s.WriteBack.PullRequest == nil || s.WriteBack.PullRequest.Provider != "GitLab" {
			add("spec.writeBack.pullRequest.provider must be GitLab in PullRequest mode")
		}
	default:
		add("spec.writeBack.mode must be Direct or PullRequest, not %q", s.WriteBack.Mode)
	}
	if _, err := time.ParseDuration(s.Interval); err != nil {
		add("spec.interval: %v", err)
	}
	for field, globs := range map[string][]string{
		"allowFlags": s.Policy.AllowFlags, "denyFlags": s.Policy.DenyFlags, "allowEnv": s.Policy.AllowEnv,
		"denyEnv": s.Policy.DenyEnv, "allowPassthrough": s.Policy.AllowPassthrough,
	} {
		for _, g := range globs {
			if !validGlob(g) {
				add("spec.policy.%s: invalid glob %q", field, g)
			}
		}
	}
	if len(s.Targets) == 0 {
		add("spec.targets needs at least one target")
	}
	for i, t := range s.Targets {
		problems = append(problems, t.problems(fmt.Sprintf("spec.targets[%d]", i))...)
	}
	if s.Alerts != nil {
		problems = append(problems, s.Alerts.problems(s.Environment)...)
	}
	if len(problems) == 0 {
		return nil
	}
	slices.Sort(problems)
	return errors.New(strings.Join(problems, "\n"))
}

func (t Target) problems(at string) []string {
	var out []string
	switch {
	case path.IsAbs(t.Path) || slices.Contains(strings.Split(t.Path, "/"), ".."):
		out = append(out, fmt.Sprintf("%s.path must be relative and must not contain ..", at))
	case !validGlob(t.Path):
		out = append(out, fmt.Sprintf("%s.path: invalid glob %q", at, t.Path))
	}
	if len(t.Workloads) == 0 {
		out = append(out, fmt.Sprintf("%s.workloads needs at least one workload", at))
	}
	for j, w := range t.Workloads {
		out = append(out, w.problems(fmt.Sprintf("%s.workloads[%d]", at, j))...)
	}
	return out
}

func (w Workload) problems(at string) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, at+"."+fmt.Sprintf(format, args...)) }
	if !slices.Contains(workloadKinds, w.Kind) {
		add("kind must be one of %s", strings.Join(workloadKinds, ", "))
	}
	if (w.Name == "") == (w.NameSelector == "") {
		add("set exactly one of name and nameSelector")
	} else if w.NameSelector != "" && !validGlob(w.NameSelector) {
		add("nameSelector: invalid glob %q", w.NameSelector)
	}
	if err := names.Label("container", w.Container); err != nil {
		add("%v", err)
	}
	if w.Render.As != RenderArgs && w.Render.As != RenderEnv {
		add("render.as must be Args or Env")
	}
	joined := strings.Join(w.Render.ArgTemplate, "\x00")
	switch {
	case strings.Count(joined, "{name}") != 1 || strings.Count(joined, "{value}") != 1:
		add("render.argTemplate must contain {name} and {value} exactly once each")
	case strings.Index(joined, "{value}") < strings.Index(joined, "{name}"):
		// Existing flags in the base are recognised by the text before {value}.
		add("render.argTemplate must put {name} before {value}")
	}
	if !slices.Contains([]string{SchemaEnforce, SchemaWarn, SchemaOff}, w.SchemaCheck) {
		add("schemaCheck must be Enforce, Warn or Off")
	}
	return out
}

func validGlob(g string) bool {
	_, err := path.Match(g, "")
	return err == nil
}
