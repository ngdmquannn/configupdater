package component

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/ngdmquannn/configupdater/internal/manifest"
)

// Write renders the Component into dir/app-config with WriteDir.
func Write(dir string, h Header, patches []Patch) (changed bool, err error) {
	want, err := Files(h, patches)
	if err != nil {
		return false, err
	}
	return WriteDir(filepath.Join(dir, manifest.ComponentDir), want)
}

// WriteDir makes target hold exactly the files in want. It returns false
// and touches nothing when it already does. Otherwise it writes a fresh
// directory next to target and swaps it in, so stale files disappear. It
// refuses to write through a symlinked target and refuses file names with
// a path in them; the caller checks that the parent directories are not
// symlinks.
func WriteDir(target string, want map[string][]byte) (changed bool, err error) {
	for name := range want {
		if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
			return false, fmt.Errorf("file name %q must be a plain name inside %s", name, target)
		}
	}
	if info, err := os.Lstat(target); err == nil && !info.IsDir() {
		return false, fmt.Errorf("%s is not a directory (a symlink?); refusing to write", target)
	}
	if same(target, want) {
		return false, nil
	}
	tmp, err := os.MkdirTemp(filepath.Dir(target), "."+filepath.Base(target)+"-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(tmp)
	for name, data := range want {
		if err := os.WriteFile(filepath.Join(tmp, name), data, 0o600); err != nil {
			return false, err
		}
	}
	// nosemgrep: incorrect-default-permission -- a normal directory in a Git checkout, as #nosec below says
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
	want, err := Files(h, patches)
	if err != nil {
		return false, err
	}
	return same(filepath.Join(dir, manifest.ComponentDir), want), nil
}

// same reports whether dir holds exactly the files in want, as regular
// files. It reads through os.Root and never more than one byte past the
// expected size, so a symlink or a device in the directory can't make it
// read outside or forever.
func same(dir string, want map[string][]byte) bool {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(want) {
		return false
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		if !e.Type().IsRegular() {
			return false
		}
		names[i] = e.Name()
	}
	if !slices.Equal(names, slices.Sorted(maps.Keys(want))) {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	for name, data := range want {
		f, err := root.Open(name)
		if err != nil {
			return false
		}
		got, err := io.ReadAll(io.LimitReader(f, int64(len(data))+1))
		_ = f.Close() // read-only; nothing to flush
		if err != nil || !bytes.Equal(got, data) {
			return false
		}
	}
	return true
}
