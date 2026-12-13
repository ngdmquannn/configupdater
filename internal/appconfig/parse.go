package appconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io"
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

// Parse reads one app-config.yaml document. It rejects files over MaxSize,
// invalid UTF-8, anything other than exactly one document, anchors and
// aliases, unknown or duplicate keys, and values that are not scalars.
func Parse(data []byte) (*AppConfig, error) {
	if len(data) > MaxSize {
		return nil, fmt.Errorf("file is %d bytes, larger than the 64 KiB limit", len(data))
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
		return nil, err
	}
	if raw.APIVersion != APIVersion {
		return nil, fmt.Errorf("apiVersion is %q, want %q", raw.APIVersion, APIVersion)
	}
	if raw.Kind != Kind {
		return nil, fmt.Errorf("kind is %q, want %q", raw.Kind, Kind)
	}
	if len(raw.Workloads) == 0 {
		return nil, errors.New("workloads is empty; list at least one container")
	}

	cfg := &AppConfig{Overrides: map[string]map[string]WorkloadConfig{}}
	var err error
	if cfg.Workloads, err = convertWorkloads(raw.Workloads); err != nil {
		return nil, err
	}
	for env, workloads := range raw.Overrides {
		if cfg.Overrides[env], err = convertWorkloads(workloads); err != nil {
			return nil, fmt.Errorf("overrides.%s: %w", env, err)
		}
	}
	return cfg, nil
}

// checkDocument requires exactly one YAML document with no anchors or aliases.
func checkDocument(data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("file is empty")
		}
		return err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("file must contain exactly one YAML document")
	}
	return rejectAnchors(&doc)
}

func rejectAnchors(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return fmt.Errorf("line %d: YAML anchors and aliases are not allowed", n.Line)
	}
	for _, child := range n.Content {
		if err := rejectAnchors(child); err != nil {
			return err
		}
	}
	return nil
}

func convertWorkloads(raw map[string]rawWorkload) (map[string]WorkloadConfig, error) {
	out := make(map[string]WorkloadConfig, len(raw))
	for name, rw := range raw {
		w, err := rw.convert()
		if err != nil {
			return nil, fmt.Errorf("workload %s: %w", name, err)
		}
		out[name] = w
	}
	return out, nil
}

func (rw rawWorkload) convert() (WorkloadConfig, error) {
	var w WorkloadConfig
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
	for name, n := range nodes {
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
		return "", fmt.Errorf("line %d: %s %s: value must be a string, number or boolean", n.Line, what, name)
	case n.Tag == "!!null":
		return "", fmt.Errorf("line %d: %s %s: value is missing; write \"\" for an empty value", n.Line, what, name)
	}
	return n.Value, nil
}
