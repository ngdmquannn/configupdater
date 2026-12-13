// Package flagschema reads the flag schema attached to an image and checks
// that a workload's configuration only uses names the image declares.
package flagschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/ngdmquannn/configupdater/internal/appconfig"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

// Schema lists the flag and env names one image accepts. Passthrough names
// are rendered like flags, so they are checked against Flags.
type Schema struct {
	Flags []string `json:"flags"`
	Env   []string `json:"env"`
}

// Parse reads a flag schema: one JSON object with no unknown fields and no
// name listed twice.
func Parse(data []byte) (*Schema, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var s Schema
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("invalid flag schema: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("flag schema must contain exactly one JSON object")
	}
	for field, names := range map[string][]string{"flags": s.Flags, "env": s.Env} {
		if dup := firstDuplicate(names); dup != "" {
			return nil, fmt.Errorf("flag schema lists %q twice in %s", dup, field)
		}
	}
	return &s, nil
}

func firstDuplicate(names []string) string {
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		if seen[n] {
			return n
		}
		seen[n] = true
	}
	return ""
}

// Check reports every flag or passthrough name missing from s.Flags and every
// env name missing from s.Env, sorted.
func Check(s *Schema, environment, workload string, w appconfig.WorkloadConfig) []validate.Violation {
	var out []validate.Violation
	report := func(kind string, names, declared []string) {
		for _, name := range names {
			if !slices.Contains(declared, name) {
				out = append(out, validate.Violation{
					Environment: environment, Workload: workload, Key: name, Rule: validate.RuleSchema,
					Message: kind + " is not in the image's flag schema",
				})
			}
		}
	}
	report("flag", slices.Collect(maps.Keys(w.Flags)), s.Flags)
	report("passthrough name", w.Passthrough, s.Flags)
	report("env", slices.Collect(maps.Keys(w.Env)), s.Env)
	validate.Sort(out)
	return out
}
