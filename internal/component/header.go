package component

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// maxHeaderFile bounds how much of kustomization.yaml ReadHeader reads.
const maxHeaderFile = 64 << 10

// ErrNoHeader wraps every ReadHeader failure: the directory has no
// kustomization.yaml that starts with a header Files would write.
var ErrNoHeader = errors.New("no ConfigUpdater header")

// ReadHeader reads the header of dir/kustomization.yaml, where dir is an
// app-config directory. It follows no symlinks, reads regular files only and
// at most maxHeaderFile bytes, and accepts exactly the lines Files writes.
func ReadHeader(dir string) (Header, error) {
	data, err := readKustomization(dir)
	if err != nil {
		return Header{}, fmt.Errorf("%w: %s: %w", ErrNoHeader, dir, err)
	}
	h, err := parseHeader(string(data))
	if err != nil {
		return Header{}, fmt.Errorf("%w: %s/kustomization.yaml: %w", ErrNoHeader, dir, err)
	}
	return h, nil
}

func readKustomization(dir string) ([]byte, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("not a directory (a symlink?)")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if opened, err := root.Stat("."); err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("directory changed while opening it")
	}
	const name = "kustomization.yaml"
	info, err = root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New(name + " is not a regular file (a symlink?)")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close() // read-only; nothing to flush
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, errors.New(name + " changed while opening it")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxHeaderFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxHeaderFile {
		return nil, fmt.Errorf("%s is larger than %d KiB", name, maxHeaderFile>>10)
	}
	return data, nil
}

// parseHeader is the inverse of Header.comment.
func parseHeader(s string) (Header, error) {
	rest, ok := strings.CutPrefix(s, generated)
	if !ok {
		return Header{}, errors.New("first line is not the generated-code marker")
	}
	var lines [3]string
	for i := range lines {
		if lines[i], rest, ok = strings.Cut(rest, "\n"); !ok {
			return Header{}, errors.New("header ends early")
		}
	}
	var h Header
	h.Source, ok = strings.CutPrefix(lines[0], "# source: ")
	if !ok {
		return Header{}, errors.New("missing # source: line")
	}
	h.Digest, ok = strings.CutPrefix(lines[1], "# digest: ")
	if !ok {
		return Header{}, errors.New("missing # digest: line")
	}
	cu, ok := strings.CutPrefix(lines[2], "# configupdater: ")
	cu, closed := strings.CutSuffix(cu, ")")
	i := strings.LastIndex(cu, " (environment: ")
	if !ok || !closed || i < 0 {
		return Header{}, errors.New("missing # configupdater: <namespace/name> (environment: <env>) line")
	}
	h.ConfigUpdater, h.Environment = cu[:i], cu[i+len(" (environment: "):]
	return h, h.check()
}
