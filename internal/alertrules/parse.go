package alertrules

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/ngdmquannn/configupdater/internal/strictyaml"
)

// rawFile mirrors the Prometheus rule file layout. Unknown fields, such as
// a group's limit or query_offset, are rejected.
type rawFile struct {
	Groups []rawGroup `yaml:"groups"`
}

type rawGroup struct {
	Name     string    `yaml:"name"`
	Interval string    `yaml:"interval"`
	Rules    []rawRule `yaml:"rules"`
}

type rawRule struct {
	Alert         string            `yaml:"alert"`
	Record        string            `yaml:"record"`
	Expr          string            `yaml:"expr"`
	For           string            `yaml:"for"`
	KeepFiringFor string            `yaml:"keep_firing_for"`
	Labels        map[string]string `yaml:"labels"`
	Annotations   map[string]string `yaml:"annotations"`
}

// Parse reads one rule file. It rejects files over 64 KiB, invalid UTF-8,
// anything but one plain YAML mapping (see internal/strictyaml), unknown
// fields, rules that are neither or both of alert and record, fields a
// recording rule can't have, and files over the limits. It moves the
// SkipEnvsLabel label to Rule.SkipEnvs. Names, labels and values are left
// to Check.
func Parse(data []byte) (*File, error) {
	if len(data) > maxSize {
		return nil, fmt.Errorf("file is larger than the %d KiB limit", maxSize>>10)
	}
	if !utf8.Valid(data) {
		return nil, errors.New("file is not valid UTF-8")
	}
	if err := strictyaml.CheckDocument(data, "groups"); err != nil {
		return nil, err
	}
	var raw rawFile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil {
		return nil, strictyaml.ReadableError(err)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, strictyaml.ReadableError(err)
	}
	groupLines, ruleLines := lines(&root)

	if len(raw.Groups) > MaxGroups {
		return nil, fmt.Errorf("%d groups; the limit is %d", len(raw.Groups), MaxGroups)
	}
	switch n := countRules(raw.Groups); {
	case n > MaxRules:
		return nil, fmt.Errorf("%d rules; the limit is %d", n, MaxRules)
	case n == 0:
		// Rendered, it would delete every alert of the environment.
		return nil, errors.New("file has no rules")
	}
	f := &File{Groups: make([]Group, 0, len(raw.Groups))}
	for i, rg := range raw.Groups {
		g := Group{Name: rg.Name, Interval: rg.Interval, Line: groupLines[i], Rules: make([]Rule, 0, len(rg.Rules))}
		for j, rr := range rg.Rules {
			r, err := rr.convert(ruleLines[i][j])
			if err != nil {
				return nil, fmt.Errorf("line %d: rule %q: %w", ruleLines[i][j], rr.name(), err)
			}
			g.Rules = append(g.Rules, r)
		}
		f.Groups = append(f.Groups, g)
	}
	return f, nil
}

func countRules(groups []rawGroup) int {
	n := 0
	for _, g := range groups {
		n += len(g.Rules)
	}
	return n
}

// name is the name the error for this rule shows: the alert name, or the
// recorded name when there is no alert.
func (rr rawRule) name() string { return Rule{Alert: rr.Alert, Record: rr.Record}.Name() }

func (rr rawRule) convert(line int) (Rule, error) {
	switch {
	case (rr.Alert == "") == (rr.Record == ""):
		return Rule{}, errors.New("set exactly one of alert and record")
	case strings.TrimSpace(rr.Expr) == "":
		return Rule{}, errors.New("expr is required")
	case len(rr.Expr) > maxExpr:
		return Rule{}, fmt.Errorf("expr is larger than %d KiB", maxExpr>>10)
	case labelCount(rr.Labels) > MaxLabels:
		return Rule{}, fmt.Errorf("%d labels; the limit is %d", labelCount(rr.Labels), MaxLabels)
	case len(rr.Annotations) > MaxAnnotations:
		return Rule{}, fmt.Errorf("%d annotations; the limit is %d", len(rr.Annotations), MaxAnnotations)
	}
	if rr.Record != "" {
		// Prometheus rejects these on recording rules.
		switch {
		case len(rr.Annotations) > 0:
			return Rule{}, errors.New("annotations are only allowed on alerting rules")
		case rr.For != "":
			return Rule{}, errors.New("for is only allowed on alerting rules")
		case rr.KeepFiringFor != "":
			return Rule{}, errors.New("keep_firing_for is only allowed on alerting rules")
		}
	}
	for what, m := range map[string]map[string]string{"label": rr.Labels, "annotation": rr.Annotations} {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if len(m[k]) > maxValue {
				return Rule{}, fmt.Errorf("%s %s is larger than %d KiB", what, k, maxValue>>10)
			}
		}
	}
	r := Rule{Alert: rr.Alert, Record: rr.Record, Expr: rr.Expr, For: rr.For, KeepFiringFor: rr.KeepFiringFor,
		Labels: maps.Clone(rr.Labels), Annotations: maps.Clone(rr.Annotations), Line: line}
	if skip, ok := r.Labels[SkipEnvsLabel]; ok {
		delete(r.Labels, SkipEnvsLabel)
		for _, env := range strings.Split(skip, ",") {
			r.SkipEnvs = append(r.SkipEnvs, strings.TrimSpace(env))
		}
	}
	return r, nil
}

// labelCount counts labels without SkipEnvsLabel, which never reaches
// the output.
func labelCount(labels map[string]string) int {
	if _, ok := labels[SkipEnvsLabel]; ok {
		return len(labels) - 1
	}
	return len(labels)
}

// lines returns the line of every group and of every rule in each group,
// in file order. The strict decode succeeded, so the shapes match.
func lines(root *yaml.Node) (groups []int, rules [][]int) {
	doc := root.Content[0]
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Value != "groups" {
			continue
		}
		for _, g := range doc.Content[i+1].Content {
			groups = append(groups, g.Line)
			var rl []int
			for k := 0; k+1 < len(g.Content); k += 2 {
				if g.Content[k].Value == "rules" {
					for _, r := range g.Content[k+1].Content {
						rl = append(rl, r.Line)
					}
				}
			}
			rules = append(rules, rl)
		}
	}
	return groups, rules
}
