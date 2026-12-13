package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sigs.k8s.io/kustomize/api/resmap"
)

// buildDir opens root and builds dir, for tests that build once.
func buildDir(root, dir string) (resmap.ResMap, error) {
	c, err := Open(root)
	if err != nil {
		return nil, err
	}
	return c.Build(dir)
}

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBuildExampleIgnoresExistingComponent(t *testing.T) {
	rm, err := buildDir("../../examples/sharded-server/gitops", "shard-1")
	if err != nil {
		t.Fatal(err)
	}
	out, err := rm.AsYaml()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "--database-url") || strings.Contains(string(out), "ARENA_ENV") {
		t.Fatalf("build should contain the base args and none of the generated ones:\n%s", out)
	}
}

func TestBuildWithoutComponentDirectory(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"dev/kustomization.yaml": "resources: [cm.yaml]\ncomponents: [app-config]\n",
		"dev/cm.yaml":            "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: x}\n",
	})
	if _, err := buildDir(root, "dev"); err != nil {
		t.Fatalf("Build: %v", err)
	}
}

func TestBuildRejectsRemote(t *testing.T) {
	for name, kustomization := range map[string]string{
		"https resource":     "resources: [https://example.com/deploy.yaml]",
		"github shorthand":   "resources: [github.com/example/repo//deploy?ref=v1]",
		"uppercase host":     "resources: [GITHUB.COM/example/repo]",
		"scp style":          "resources: ['deploy@git.example.com:org/repo.git//base']",
		"git prefix":         "resources: ['git::git@git.example.com:org/repo']",
		"version query":      "resources: [git.example.com/org/repo?version=v1]",
		"patch path":         "patches: [{path: 'https://169.254.169.254/latest'}]",
		"json6902 path":      "patchesJson6902: [{path: 'https://example.com/p.yaml', target: {kind: Deployment, name: x}}]",
		"generator file":     "configMapGenerator: [{name: c, files: ['k=https://example.com/f']}]",
		"generator env":      "secretGenerator: [{name: s, envs: ['https://example.com/env']}]",
		"openapi":            "openapi: {path: 'https://example.com/schema.json'}",
		"replacement path":   "replacements: [{path: 'https://example.com/r.yaml'}]",
		"crds":               "crds: ['https://example.com/crd.yaml']",
		"helm chart":         "helmCharts: [{name: x, repo: 'https://charts.example.com'}]",
		"missing local file": "resources: [nothing-here.yaml]",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, map[string]string{"dev/kustomization.yaml": kustomization + "\n"})
			_, err := buildDir(root, "dev")
			if err == nil || !strings.Contains(err.Error(), "dev/kustomization.yaml") {
				t.Fatalf("Build = %v, want an error naming the kustomization", err)
			}
		})
	}
}

func TestBuildOnlyChecksReachableKustomizations(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"base/kustomization.yaml":  "resources: [cm.yaml]\n",
		"base/cm.yaml":             "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: x}\n",
		"dev/kustomization.yaml":   "resources: [../base]\nconfigMapGenerator: [{name: g, files: [key=data.txt], literals: [a=b]}]\n",
		"dev/data.txt":             "x",
		"other/kustomization.yaml": "resources: [https://example.com/x.yaml]\n",
	})
	if _, err := buildDir(root, "dev"); err != nil {
		t.Fatalf("Build: %v", err)
	}
}

func TestBuildIgnoresSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	write(t, filepath.Dir(outside), map[string]string{"outside.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: s}\n"})
	write(t, root, map[string]string{"dev/kustomization.yaml": "resources: [linked.yaml]\n"})
	if err := os.Symlink(outside, filepath.Join(root, "dev", "linked.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := buildDir(root, "dev"); err == nil {
		t.Fatal("Build followed a symlink out of the checkout")
	}
}
