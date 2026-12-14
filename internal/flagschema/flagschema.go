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

// maxSize is the largest flag schema accepted, in bytes.
const maxSize = 64 << 10

// Schema lists the flag and env names one image accepts. Passthrough names
// are rendered like flags, so they are checked against Flags.
type Schema struct {
	Flags []string `json:"flags"`
	Env   []string `json:"env"`
}

// field describes one key of the schema object: where it is stored and how
// its names are checked.
type field struct {
	names *[]string
	check func(string) error
}

// Parse reads a flag schema: one JSON object whose keys are exactly "flags"
// and "env", each at most once, holding valid, distinct names. A schema that
// lists no names at all is rejected.
func Parse(data []byte) (*Schema, error) {
	if len(data) > maxSize {
		return nil, fmt.Errorf("flag schema is larger than the %d KiB limit", maxSize>>10)
	}
	var s Schema
	fields := map[string]field{
		"flags": {&s.Flags, validate.FlagNameError},
		"env":   {&s.Env, validate.EnvNameError},
	}
	if err := decodeObject(data, fields); err != nil {
		return nil, fmt.Errorf("invalid flag schema: %w", err)
	}
	if len(s.Flags) == 0 && len(s.Env) == 0 {
		return nil, errors.New("flag schema lists no flags and no env names")
	}
	return &s, nil
}

// decodeObject reads one JSON object token by token, so key matching is
// exact and repeated keys are caught, unlike encoding/json's struct decoding.
func decodeObject(data []byte, fields map[string]field) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return errors.New("want one JSON object")
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		f, ok := fields[key]
		switch {
		case !ok:
			return fmt.Errorf("unknown field %q", key)
		case seen[key]:
			return fmt.Errorf("field %q appears twice", key)
		}
		seen[key] = true
		if err := decodeNames(dec, key, f); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("want exactly one JSON object")
	}
	return nil
}

func decodeNames(dec *json.Decoder, key string, f field) error {
	var names []string
	if err := dec.Decode(&names); err != nil || names == nil {
		return fmt.Errorf("%s must be a list of strings", key)
	}
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		if err := f.check(n); err != nil {
			return fmt.Errorf("%s: %q: %w", key, n, err)
		}
		if seen[n] {
			return fmt.Errorf("%s lists %q twice", key, n)
		}
		seen[n] = true
	}
	*f.names = names
	return nil
}

// Check reports every flag or passthrough name missing from s.Flags and every
// env name missing from s.Env, sorted.
func Check(s *Schema, environment, workload string, w appconfig.WorkloadConfig) []validate.Violation {
	var out []validate.Violation
	report := func(kind string, names, declared []string) {
		set := make(map[string]bool, len(declared))
		for _, d := range declared {
			set[d] = true
		}
		for _, name := range names {
			if !set[name] {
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
