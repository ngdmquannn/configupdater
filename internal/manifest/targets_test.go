package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// tree creates dirs and files (paths ending without "/" are files) under a
// temporary root.
func tree(t *testing.T, paths ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, p := range paths {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if p[len(p)-1] == '/' {
			if err := os.MkdirAll(full, 0o750); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(full, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestTargets(t *testing.T) {
	root := tree(t, "shard-2/", "shard-1/", "shard-notes.txt", "other/")
	got, err := Targets(root, "shard-*")
	if err != nil || !reflect.DeepEqual(got, []string{"shard-1", "shard-2"}) {
		t.Fatalf("Targets = %v, %v; want [shard-1 shard-2]", got, err)
	}
	if _, err := Targets(root, "missing-*"); err == nil {
		t.Error("no match should be an error")
	}
}

func TestTargetsRefuseEscapes(t *testing.T) {
	root := tree(t, "overlays/dev/")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "overlays", "linked")); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"overlays/linked", "overlays/*", "../x", "/etc", "overlays/../.."} {
		if _, err := Targets(root, pattern); err == nil {
			t.Errorf("Targets(%q) succeeded, want error", pattern)
		}
	}
}

func TestTargetsSkipDotDirectories(t *testing.T) {
	root := tree(t, ".git/", ".github/", "dev/")
	got, err := Targets(root, "*")
	if err != nil || !reflect.DeepEqual(got, []string{"dev"}) {
		t.Fatalf("Targets = %v, %v; want [dev]", got, err)
	}
}
