package manifest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// containersPaths maps each workload kind to the list of containers
// ConfigUpdater reads and patches. Init and ephemeral containers are never
// patched. A kind missing here has no path: there is no fallback.
var containersPaths = map[string][]string{
	"Deployment":  {"spec", "template", "spec", "containers"},
	"StatefulSet": {"spec", "template", "spec", "containers"},
	"DaemonSet":   {"spec", "template", "spec", "containers"},
	"Rollout":     {"spec", "template", "spec", "containers"},
	"Job":         {"spec", "template", "spec", "containers"},
	"CronJob":     {"spec", "jobTemplate", "spec", "template", "spec", "containers"},
}

// ContainersPath returns the keys that lead to the containers list of kind,
// and false for a kind ConfigUpdater doesn't know.
func ContainersPath(kind string) ([]string, bool) {
	p, ok := containersPaths[kind]
	return slices.Clone(p), ok
}

// ContainerPointer is the JSON pointer to container i of a kind, such as
// /spec/template/spec/containers/1.
func ContainerPointer(kind string, i int) (string, error) {
	p, ok := containersPaths[kind]
	if !ok {
		return "", fmt.Errorf("kind %q has no containers path", kind)
	}
	return "/" + strings.Join(p, "/") + "/" + strconv.Itoa(i), nil
}
