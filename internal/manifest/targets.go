// Package manifest finds target directories in a GitOps checkout, builds
// them with Kustomize and reads the containers ConfigUpdater writes to.
package manifest

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Targets returns the directories under root that match pattern, as sorted
// slash-separated paths relative to root. It refuses absolute patterns,
// patterns with "..", and any match that is or passes through a symlink, so
// nothing outside root can be read or written.
func Targets(root, pattern string) ([]string, error) {
	if path.IsAbs(pattern) || slices.Contains(strings.Split(pattern, "/"), "..") {
		return nil, fmt.Errorf("target path %q must be relative and stay inside the checkout", pattern)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	matches, err := filepath.Glob(filepath.Join(realRoot, filepath.FromSlash(pattern)))
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, m := range matches {
		if strings.HasPrefix(filepath.Base(m), ".") {
			continue // .git and other hidden directories are never targets
		}
		rel, err := filepath.Rel(realRoot, m)
		if err != nil {
			return nil, err
		}
		resolved, err := filepath.EvalSymlinks(m)
		if err != nil {
			return nil, err
		}
		if resolved != m {
			return nil, fmt.Errorf("target %s is a symlink or passes through one", filepath.ToSlash(rel))
		}
		info, err := os.Stat(m)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			dirs = append(dirs, filepath.ToSlash(rel))
		}
	}
	if len(dirs) == 0 {
		return nil, errors.New("no directory matches target path " + pattern)
	}
	slices.Sort(dirs)
	return dirs, nil
}
