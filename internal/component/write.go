package component

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/ngdmquannn/configupdater/internal/manifest"
)

// Write renders the Component into dir/app-config. It returns false and
// touches nothing when the directory already holds exactly these files.
// Otherwise it writes a fresh directory next to it and swaps it in, so stale
// patches disappear. It refuses to write through a symlinked app-config.
func Write(dir string, h Header, patches []Patch) (changed bool, err error) {
	want, err := files(h, patches)
	if err != nil {
		return false, err
	}
	target := filepath.Join(dir, manifest.ComponentDir)
	if info, err := os.Lstat(target); err == nil && !info.IsDir() {
		return false, fmt.Errorf("%s is not a directory (a symlink?); refusing to write", target)
	}
	if same(target, want) {
		return false, nil
	}
	tmp, err := os.MkdirTemp(dir, ".app-config-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(tmp)
	for name, data := range want {
		if err := os.WriteFile(filepath.Join(tmp, name), data, 0o600); err != nil {
			return false, err
		}
	}
	if err := os.Chmod(tmp, 0o750); err != nil { // #nosec G302 -- a normal directory in a Git checkout
		return false, err
	}
	if err := os.RemoveAll(target); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, target)
}

// UpToDate reports whether dir/app-config already holds exactly what Write
// would write. It never writes.
func UpToDate(dir string, h Header, patches []Patch) (bool, error) {
	want, err := files(h, patches)
	if err != nil {
		return false, err
	}
	return same(filepath.Join(dir, manifest.ComponentDir), want), nil
}

// same reports whether dir holds exactly the files in want.
func same(dir string, want map[string][]byte) bool {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(want) {
		return false
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	if !slices.Equal(names, slices.Sorted(maps.Keys(want))) {
		return false
	}
	for name, data := range want {
		got, err := os.ReadFile(filepath.Join(dir, name)) // #nosec G304 -- name comes from want
		if err != nil || !bytes.Equal(got, data) {
			return false
		}
	}
	return true
}
