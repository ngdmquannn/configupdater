package manifest

import (
	"slices"
	"testing"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
)

func TestContainersPathCoversEveryKind(t *testing.T) {
	template := []string{"spec", "template", "spec", "containers"}
	want := map[string][]string{
		"Deployment":  template,
		"StatefulSet": template,
		"DaemonSet":   template,
		"Rollout":     template,
		"Job":         template,
		"CronJob":     {"spec", "jobTemplate", "spec", "template", "spec", "containers"},
	}
	for _, kind := range v1alpha1.WorkloadKinds() {
		if _, ok := want[kind]; !ok {
			t.Errorf("WorkloadKinds has %s, which this test doesn't cover", kind)
		}
	}
	for kind, path := range want {
		got, ok := ContainersPath(kind)
		if !ok || !slices.Equal(got, path) {
			t.Errorf("ContainersPath(%q) = %v, %v; want %v", kind, got, ok, path)
		}
	}
	p, err := ContainerPointer("CronJob", 1)
	if err != nil || p != "/spec/jobTemplate/spec/template/spec/containers/1" {
		t.Errorf("ContainerPointer(CronJob, 1) = %q, %v", p, err)
	}
}

func TestContainersPathRejects(t *testing.T) {
	for _, kind := range []string{"job", "batch/Job", "Pod", "ReplicaSet", ""} {
		if got, ok := ContainersPath(kind); ok {
			t.Errorf("ContainersPath(%q) = %v, want no path", kind, got)
		}
		if p, err := ContainerPointer(kind, 0); err == nil {
			t.Errorf("ContainerPointer(%q) = %q, want an error", kind, p)
		}
	}
}

func TestContainersPathIsACopy(t *testing.T) {
	p, _ := ContainersPath("Deployment")
	p[0] = "x"
	if again, _ := ContainersPath("Deployment"); again[0] != "spec" {
		t.Errorf("changing a returned path changed the table: %v", again)
	}
}
