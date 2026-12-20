package alertrules

import (
	"bytes"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/component"
)

// maxOutput is the largest rendered rule file or PrometheusRule, in bytes.
const maxOutput = 256 << 10

// The output types fix the key order, so the files read like hand-written
// YAML and a merge request shows only the rules that changed.
type outRule struct {
	Alert         string            `yaml:"alert,omitempty"`
	Record        string            `yaml:"record,omitempty"`
	Expr          string            `yaml:"expr"`
	For           string            `yaml:"for,omitempty"`
	KeepFiringFor string            `yaml:"keep_firing_for,omitempty"`
	Labels        map[string]string `yaml:"labels,omitempty"`
	Annotations   map[string]string `yaml:"annotations,omitempty"`
}

type outGroup struct {
	Name     string    `yaml:"name"`
	Interval string    `yaml:"interval,omitempty"`
	Limit    int       `yaml:"limit,omitempty"`
	Rules    []outRule `yaml:"rules"`
}

type ruleGroups struct {
	Groups []outGroup `yaml:"groups"`
}

type prometheusRule struct {
	APIVersion string     `yaml:"apiVersion"`
	Kind       string     `yaml:"kind"`
	Metadata   objectMeta `yaml:"metadata"`
	Spec       ruleGroups `yaml:"spec"`
}

type objectMeta struct {
	Name      string            `yaml:"name"`
	Namespace string            `yaml:"namespace"`
	Labels    map[string]string `yaml:"labels,omitempty"`
}

type kustomization struct {
	APIVersion string   `yaml:"apiVersion"`
	Kind       string   `yaml:"kind"`
	Resources  []string `yaml:"resources"`
}

// Files renders the app-alerts directory as file name to content: a
// PrometheusRule named by spec.alerts.rule and a kustomization.yaml that
// lists it, each starting with the header h. The rule file also lists, in
// a comment, the rules skipped in h.Environment.
func Files(h component.Header, a v1alpha1.Alerts, r Result) (map[string][]byte, error) {
	header, err := h.Comment()
	if err != nil {
		return nil, err
	}
	k, err := marshal(kustomization{APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization", Resources: []string{"prometheusrule.yaml"}})
	if err != nil {
		return nil, err
	}
	obj := prometheusRule{APIVersion: "monitoring.coreos.com/v1", Kind: "PrometheusRule",
		Metadata: objectMeta{Name: a.Rule.Name, Namespace: a.Rule.Namespace, Labels: a.Rule.Labels}, Spec: groups(r)}
	rule, err := marshal(obj)
	if err != nil {
		return nil, err
	}
	ruleHeader := header
	for _, name := range r.Skipped {
		// Check already enforces this; the comment must never get a line break.
		if !recordRE.MatchString(name) {
			return nil, fmt.Errorf("skipped rule name %q can't go in a comment", name)
		}
	}
	if len(r.Skipped) > 0 {
		ruleHeader += "# skipped in " + h.Environment + ": " + strings.Join(r.Skipped, ", ") + "\n"
	}
	return map[string][]byte{
		"kustomization.yaml":  append([]byte(header), k...),
		"prometheusrule.yaml": append([]byte(ruleHeader), rule...),
	}, nil
}

// RuleFile renders the same groups as Files in the plain Prometheus rule
// file layout, for promtool check rules.
func RuleFile(r Result) ([]byte, error) {
	return marshal(groups(r))
}

func groups(r Result) ruleGroups {
	out := ruleGroups{Groups: make([]outGroup, 0, len(r.Groups))}
	for _, g := range r.Groups {
		og := outGroup{Name: g.Name, Interval: g.Interval, Limit: g.Limit, Rules: make([]outRule, 0, len(g.Rules))}
		for _, rule := range g.Rules {
			og.Rules = append(og.Rules, outRule{Alert: rule.Alert, Record: rule.Record, Expr: rule.Expr, For: rule.For,
				KeepFiringFor: rule.KeepFiringFor, Labels: rule.Labels, Annotations: rule.Annotations})
		}
		out.Groups = append(out.Groups, og)
	}
	return out
}

// marshal writes v as YAML with two-space indents and enforces maxOutput.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	if b.Len() > maxOutput {
		return nil, fmt.Errorf("the rendered rules are %d bytes, larger than the %d KiB limit", b.Len(), maxOutput>>10)
	}
	return b.Bytes(), nil
}
