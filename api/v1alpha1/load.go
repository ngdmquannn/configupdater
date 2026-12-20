package v1alpha1

import (
	"cmp"
	"fmt"
	"slices"

	"sigs.k8s.io/yaml"
)

// maxSize is the largest ConfigUpdater file accepted, in bytes.
const maxSize = 64 << 10

// Load parses one ConfigUpdater, rejecting unknown and duplicate fields,
// fills in defaults and validates the spec.
func Load(data []byte) (*ConfigUpdater, error) {
	if len(data) > maxSize {
		return nil, fmt.Errorf("file is larger than the %d KiB limit", maxSize>>10)
	}
	var cu ConfigUpdater
	if err := yaml.UnmarshalStrict(data, &cu); err != nil {
		return nil, err
	}
	if cu.APIVersion != APIVersion || cu.Kind != Kind {
		return nil, fmt.Errorf("apiVersion and kind are %q %q, want %q %q", cu.APIVersion, cu.Kind, APIVersion, Kind)
	}
	cu.Default()
	if err := cu.Validate(); err != nil {
		return nil, err
	}
	return &cu, nil
}

// Default fills in the defaults from the proposal.
func (cu *ConfigUpdater) Default() {
	if cu.Spec.Interval == "" {
		cu.Spec.Interval = "2m"
	}
	if a := cu.Spec.Alerts; a != nil {
		a.MinInterval = cmp.Or(a.MinInterval, DefaultMinInterval)
		a.MaxRange = cmp.Or(a.MaxRange, DefaultMaxRange)
		a.Limit = cmp.Or(a.Limit, DefaultLimit)
	}
	for i := range cu.Spec.Targets {
		for j := range cu.Spec.Targets[i].Workloads {
			w := &cu.Spec.Targets[i].Workloads[j]
			if w.Render.As == "" {
				w.Render.As = RenderArgs
			}
			if len(w.Render.ArgTemplate) == 0 {
				w.Render.ArgTemplate = slices.Clone(DefaultArgTemplate)
			}
			if w.SchemaCheck == "" {
				w.SchemaCheck = SchemaEnforce
			}
		}
	}
}
