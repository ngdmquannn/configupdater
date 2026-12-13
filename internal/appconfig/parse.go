package appconfig

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// rawConfig mirrors the file layout. Values stay YAML nodes until they are
// checked to be scalars.
type rawConfig struct {
	APIVersion string                            `yaml:"apiVersion"`
	Kind       string                            `yaml:"kind"`
	Workloads  map[string]rawWorkload            `yaml:"workloads"`
	Overrides  map[string]map[string]rawWorkload `yaml:"overrides"`
}

type rawWorkload struct {
	Flags       map[string]yaml.Node `yaml:"flags"`
	Env         map[string]yaml.Node `yaml:"env"`
	Passthrough []yaml.Node          `yaml:"passthrough"`
}

// labelRE is a DNS-1123 label, the format of Kubernetes container names.
// Environment names use it too, since they end up in paths and logs.
var labelRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// Parse reads one app-config.yaml document. It rejects files over MaxSize,
// invalid UTF-8, anything other than one YAML mapping, anchors, aliases,
// merge keys and explicit tags, unknown or duplicate keys, values that are
// not scalars, names that break the format, and inputs over the limits.
// An error with several problems has one line per problem.
func Parse(data []byte) (*AppConfig, error) {
	if len(data) > MaxSize {
		return nil, fmt.Errorf("file is larger than the %d KiB limit", MaxSize>>10)
	}
	if !utf8.Valid(data) {
		return nil, errors.New("file is not valid UTF-8")
	}
	if err := checkDocument(data); err != nil {
		return nil, err
	}

	var raw rawConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil {
		return nil, readableError(err)
	}
	if err := raw.checkHeader(); err != nil {
		return nil, err
	}

	cfg := &AppConfig{Overrides: make(map[string]map[string]WorkloadConfig, len(raw.Overrides))}
	var err error
	if cfg.Workloads, err = convertWorkloads(raw.Workloads); err != nil {
		return nil, err
	}
	for _, env := range slices.Sorted(maps.Keys(raw.Overrides)) {
		if err := checkLabel("environment", env); err != nil {
			return nil, err
		}
		if cfg.Overrides[env], err = convertWorkloads(raw.Overrides[env]); err != nil {
			return nil, fmt.Errorf("overrides.%s: %w", env, err)
		}
	}
	return cfg, nil
}

func (raw *rawConfig) checkHeader() error {
	switch {
	case raw.APIVersion != APIVersion:
		return fmt.Errorf("apiVersion is %q, want %q", raw.APIVersion, APIVersion)
	case raw.Kind != Kind:
		return fmt.Errorf("kind is %q, want %q", raw.Kind, Kind)
	case len(raw.Workloads) == 0:
		return errors.New("workloads is empty; list at least one container")
	case len(raw.Workloads) > MaxWorkloads:
		return fmt.Errorf("workloads has %d containers; the limit is %d", len(raw.Workloads), MaxWorkloads)
	case len(raw.Overrides) > MaxEnvironments:
		return fmt.Errorf("overrides has %d environments; the limit is %d", len(raw.Overrides), MaxEnvironments)
	}
	return nil
}

func checkLabel(what, name string) error {
	if !labelRE.MatchString(name) {
		return fmt.Errorf("%s name %q must be a DNS-1123 label: lowercase letters, digits and \"-\", at most 63 characters", what, name)
	}
	return nil
}

func convertWorkloads(raw map[string]rawWorkload) (map[string]WorkloadConfig, error) {
	out := make(map[string]WorkloadConfig, len(raw))
	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if err := checkLabel("workload", name); err != nil {
			return nil, err
		}
		w, err := raw[name].convert()
		if err != nil {
			return nil, fmt.Errorf("workload %s: %w", name, err)
		}
		out[name] = w
	}
	return out, nil
}

func (rw rawWorkload) convert() (WorkloadConfig, error) {
	var w WorkloadConfig
	if n := len(rw.Flags) + len(rw.Env) + len(rw.Passthrough); n > MaxEntries {
		return w, fmt.Errorf("%d entries; the limit is %d", n, MaxEntries)
	}
	var err error
	if w.Flags, err = scalarMap("flag", rw.Flags); err != nil {
		return w, err
	}
	if w.Env, err = scalarMap("env", rw.Env); err != nil {
		return w, err
	}
	if rw.Passthrough != nil {
		w.Passthrough = make([]string, 0, len(rw.Passthrough))
		for i := range rw.Passthrough {
			name, err := scalar("passthrough entry", fmt.Sprint(i), &rw.Passthrough[i])
			if err != nil {
				return w, err
			}
			w.Passthrough = append(w.Passthrough, name)
		}
	}
	return w, nil
}

func scalarMap(what string, nodes map[string]yaml.Node) (map[string]string, error) {
	if nodes == nil {
		return nil, nil
	}
	out := make(map[string]string, len(nodes))
	for _, name := range slices.Sorted(maps.Keys(nodes)) {
		n := nodes[name]
		v, err := scalar(what, name, &n)
		if err != nil {
			return nil, err
		}
		out[name] = v
	}
	return out, nil
}

// scalar returns the source text of a scalar node. Null values are rejected
// so that a forgotten value is an error rather than an empty string.
func scalar(what, name string, n *yaml.Node) (string, error) {
	switch {
	case n.Kind != yaml.ScalarNode:
		return "", fmt.Errorf("line %d: %s %q: value must be a string, number or boolean", n.Line, what, name)
	case n.Tag == "!!null":
		return "", fmt.Errorf("line %d: %s %q: value is missing; write \"\" for an empty value", n.Line, what, name)
	}
	return n.Value, nil
}
