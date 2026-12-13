package manifest

import (
	"reflect"
	"testing"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
)

const twoDeployments = `apiVersion: apps/v1
kind: Deployment
metadata: {name: shop-b}
spec:
  template:
    spec:
      containers:
        - {name: proxy, image: proxy:1}
        - name: api
          image: shop:1
          command: [/app, "--db=$(DB_URL)"]
          env:
            - {name: MODE, value: "$(PROFILE)-x"}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: shop-a}
spec:
  template:
    spec:
      containers:
        - {name: api, image: shop:1, args: [-port=8080]}
---
apiVersion: argoproj.io/v1alpha1
kind: Rollout
metadata: {name: shop-r}
spec:
  template:
    spec:
      containers:
        - {name: api, image: shop:1}
`

func workloadsIn(t *testing.T, w v1alpha1.Workload) ([]Container, error) {
	t.Helper()
	root := t.TempDir()
	write(t, root, map[string]string{
		"dev/kustomization.yaml": "resources: [all.yaml]\n",
		"dev/all.yaml":           twoDeployments,
	})
	rm, err := buildDir(root, "dev")
	if err != nil {
		t.Fatal(err)
	}
	return Workloads(rm, w)
}

func TestWorkloadsBySelector(t *testing.T) {
	got, err := workloadsIn(t, v1alpha1.Workload{Kind: "Deployment", NameSelector: "shop-*", Container: "api"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Container{
		{Kind: "Deployment", Name: "shop-a", Index: 0, Args: []string{"-port=8080"}, Image: "shop:1"},
		{Kind: "Deployment", Name: "shop-b", Index: 1, Command: []string{"/app", "--db=$(DB_URL)"}, Env: []string{"MODE"}, Refs: []string{"DB_URL", "PROFILE"}, Image: "shop:1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Workloads =\n%+v\nwant\n%+v", got, want)
	}
}

func TestWorkloadsRollout(t *testing.T) {
	got, err := workloadsIn(t, v1alpha1.Workload{Kind: "Rollout", Name: "shop-r", Container: "api"})
	if err != nil || len(got) != 1 || got[0].Name != "shop-r" {
		t.Fatalf("Workloads = %+v, %v", got, err)
	}
}

func TestWorkloadsNoMatch(t *testing.T) {
	if _, err := workloadsIn(t, v1alpha1.Workload{Kind: "StatefulSet", NameSelector: "*", Container: "api"}); err == nil {
		t.Error("no matching workload should be an error")
	}
	if _, err := workloadsIn(t, v1alpha1.Workload{Kind: "Deployment", Name: "shop-a", Container: "web"}); err == nil {
		t.Error("a missing container should be an error")
	}
}

func TestWorkloadsExample(t *testing.T) {
	rm, err := buildDir("../../examples/sharded-server/gitops", "shard-1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Workloads(rm, v1alpha1.Workload{Kind: "Deployment", NameSelector: "shard-*", Container: "server"})
	if err != nil || len(got) != 1 {
		t.Fatalf("Workloads = %+v, %v", got, err)
	}
	c := got[0]
	if c.Image != "registry.example.com/game/arena-server:dev-a1b2c3d4" || !reflect.DeepEqual(c.Refs, []string{"DATABASE_URL", "SERVER_KEY"}) {
		t.Errorf("container = %+v", c)
	}
}

func TestWorkloadsRejectUnsafeNames(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"dev/kustomization.yaml": "resources: [d.yaml]\n",
		"dev/d.yaml":             "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: Bad_Name}\nspec: {template: {spec: {containers: [{name: api}]}}}\n",
	})
	rm, err := buildDir(root, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Workloads(rm, v1alpha1.Workload{Kind: "Deployment", NameSelector: "*", Container: "api"}); err == nil {
		t.Fatal("a workload name that isn't a DNS-1123 subdomain should be an error")
	}
}
