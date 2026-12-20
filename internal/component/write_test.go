package component

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteIsIdempotentAndRemovesStaleFiles(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "app-config", "old.patch.yaml")
	if err := os.MkdirAll(filepath.Dir(stale), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(dir, header, []Patch{shard("shard-1", "-a=1")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale patch still exists: %v", err)
	}
	k := filepath.Join(dir, "app-config", "kustomization.yaml")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(k, old, old); err != nil {
		t.Fatal(err)
	}
	changed, err := Write(dir, header, []Patch{shard("shard-1", "-a=1")})
	info, _ := os.Stat(k)
	if err != nil || changed || !info.ModTime().Equal(old) {
		t.Fatalf("second Write: changed=%v err=%v mtime moved=%v", changed, err, !info.ModTime().Equal(old))
	}
}

func TestWriteLimitsAndSymlinks(t *testing.T) {
	big := make([]string, 0, 400)
	for i := 0; i < 400; i++ {
		big = append(big, "--flag-with-a-long-name=value")
	}
	if _, err := Write(t.TempDir(), header, []Patch{shard("shard-1", big...)}); err == nil || !strings.Contains(err.Error(), "8 KiB") {
		t.Errorf("Write = %v, want the 8 KiB limit", err)
	}
	dir := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "app-config")); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(dir, header, []Patch{shard("shard-1", "-a=1")}); err == nil {
		t.Error("Write followed a symlinked app-config")
	}
}

func TestUpToDate(t *testing.T) {
	dir := t.TempDir()
	patches := []Patch{shard("shard-1", "-a=1")}
	if ok, err := UpToDate(dir, header, patches); ok || err != nil {
		t.Fatalf("UpToDate before writing = %v, %v; want false", ok, err)
	}
	if _, err := Write(dir, header, patches); err != nil {
		t.Fatal(err)
	}
	if ok, err := UpToDate(dir, header, patches); !ok || err != nil {
		t.Fatalf("UpToDate after writing = %v, %v; want true", ok, err)
	}
	if ok, _ := UpToDate(dir, header, []Patch{shard("shard-1", "-a=2")}); ok {
		t.Fatal("UpToDate should notice a changed value")
	}
}

func TestWriteDoesNotFollowSymlinkedFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(dir, header, []Patch{shard("shard-1", "-a=1")}); err != nil {
		t.Fatal(err)
	}
	k := filepath.Join(dir, "app-config", "kustomization.yaml")
	if err := os.Remove(k); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/zero", k); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := Write(dir, header, []Patch{shard("shard-1", "-a=1")}); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Write read through a symlink to /dev/zero")
	}
	info, err := os.Lstat(filepath.Join(dir, "app-config", "kustomization.yaml"))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("kustomization.yaml should be a regular file now: %v %v", info, err)
	}
}
