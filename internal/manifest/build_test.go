package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	rm, err := Build("../../examples/sharded-server/gitops", "shard-1")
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
	if _, err := Build(root, "dev"); err != nil {
		t.Fatalf("Build: %v", err)
	}
}

func TestBuildRejectsRemote(t *testing.T) {
	for _, ref := range []string{
		"https://example.com/deploy.yaml",
		"github.com/example/repo//deploy?ref=v1",
		"git@github.com:example/repo.git",
	} {
		root := t.TempDir()
		write(t, root, map[string]string{"dev/kustomization.yaml": "resources:\n  - " + ref + "\n"})
		_, err := Build(root, "dev")
		if err == nil || !strings.Contains(err.Error(), "remote") {
			t.Errorf("Build with %s = %v, want a remote resource error", ref, err)
		}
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
	if _, err := Build(root, "dev"); err == nil {
		t.Fatal("Build followed a symlink out of the checkout")
	}
}
