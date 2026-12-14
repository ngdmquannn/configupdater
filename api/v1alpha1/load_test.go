package v1alpha1

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func loadFile(t *testing.T, path string) *ConfigUpdater {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cu, err := Load(data)
	if err != nil {
		t.Fatalf("Load(%s): %v", path, err)
	}
	return cu
}

func TestLoadExamples(t *testing.T) {
	cu := loadFile(t, "../../examples/sharded-server/configupdater.yaml")
	if cu.Spec.Environment != "dev" || len(cu.Spec.Targets) != 1 {
		t.Fatalf("spec = %+v", cu.Spec)
	}
	w := cu.Spec.Targets[0].Workloads[0]
	want := Workload{Kind: "Deployment", NameSelector: "shard-*", Container: "server",
		Render: Render{As: RenderArgs, ArgTemplate: []string{"--var", "{name}={value}"}}, SchemaCheck: SchemaWarn}
	if !reflect.DeepEqual(w, want) {
		t.Errorf("workload = %+v, want %+v", w, want)
	}
	shop := loadFile(t, "../../examples/go-service/configupdater.yaml")
	if shop.Spec.WriteBack.PullRequest.Provider != "GitLab" || shop.Spec.Interval != "5m" {
		t.Errorf("writeBack = %+v, interval %q", shop.Spec.WriteBack, shop.Spec.Interval)
	}
}

const minimal = `apiVersion: configupdater.ngdmquannn.github.io/v1alpha1
kind: ConfigUpdater
metadata: {name: x, namespace: configupdater-system}
spec:
  source: {repository: registry.example.com/a/b, tagPattern: '^dev-(?P<seq>[0-9]+)$'}
  environment: dev
  writeBack: {repository: https://git.example.com/a.git, branch: dev, mode: Direct, credentials: {secretRef: {name: w}}}
  targets:
    - path: overlays/dev
      workloads:
        - {kind: Deployment, name: api, container: api}
`

func TestLoadDefaults(t *testing.T) {
	cu, err := Load([]byte(minimal))
	if err != nil {
		t.Fatal(err)
	}
	w := cu.Spec.Targets[0].Workloads[0]
	if w.Render.As != RenderArgs || !reflect.DeepEqual(w.Render.ArgTemplate, []string{"--{name}={value}"}) || w.SchemaCheck != SchemaEnforce {
		t.Errorf("defaults not applied: %+v", w)
	}
	if cu.Spec.Interval != "2m" {
		t.Errorf("interval = %q, want 2m", cu.Spec.Interval)
	}
}

func TestLoadIsStrict(t *testing.T) {
	for name, doc := range map[string]string{
		"unknown field": strings.Replace(minimal, "environment: dev", "environment: dev\n  region: eu", 1),
		"wrong kind":    strings.Replace(minimal, "kind: ConfigUpdater", "kind: AppConfig", 1),
		"wrong version": strings.Replace(minimal, "/v1alpha1", "/v1", 1),
		"oversize":      minimal + "#" + strings.Repeat("x", maxSize),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load([]byte(doc)); err == nil {
				t.Fatal("Load succeeded, want error")
			}
		})
	}
}
