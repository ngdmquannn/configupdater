package component

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ngdmquannn/configupdater/internal/manifest"
)

// maxHeaderFile bounds how much of kustomization.yaml ReadHeader reads.
const maxHeaderFile = 64 << 10

var (
	// ErrNoHeader means there is no header to read: the directory or
	// kustomization.yaml is missing, or the file doesn't start with the
	// generated-code marker.
	ErrNoHeader = errors.New("no ConfigUpdater header")
	// ErrMalformedHeader means a header is there but can't be trusted: a
	// line after the marker is wrong, or the file is oversized, a symlink
	// or otherwise not a regular file.
	ErrMalformedHeader = errors.New("malformed ConfigUpdater header")
)

// ReadHeader reads the header Files wrote to dir/app-config/kustomization.yaml.
// It refuses a symlinked app-config or kustomization.yaml, reads regular
// files only and at most maxHeaderFile bytes, and accepts exactly the lines
// Files writes. It trusts dir and its parents, so pass a directory that
// manifest.Targets returned: Targets rejects symlinks along that path.
func ReadHeader(dir string) (Header, error) {
	data, err := readKustomization(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Header{}, fmt.Errorf("%w: %w", ErrNoHeader, err)
		}
		return Header{}, fmt.Errorf("%w: %w", ErrMalformedHeader, err)
	}
	h, err := parseHeader(string(data))
	if err != nil {
		return Header{}, fmt.Errorf("%s: %w", filepath.Join(dir, manifest.ComponentDir, "kustomization.yaml"), err)
	}
	return h, nil
}

// readKustomization returns only *fs.PathError errors, each naming the full
// path once.
func readKustomization(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	full := func(err error) error {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			pe.Path = filepath.Join(dir, pe.Path)
		}
		return err
	}
	name := filepath.Join(manifest.ComponentDir, "kustomization.yaml")
	if info, err := root.Lstat(manifest.ComponentDir); err != nil {
		return nil, full(err)
	} else if !info.IsDir() {
		return nil, full(&fs.PathError{Op: "read", Path: manifest.ComponentDir, Err: errors.New("not a directory (a symlink?)")})
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, full(err)
	}
	if !info.Mode().IsRegular() {
		return nil, full(&fs.PathError{Op: "read", Path: name, Err: errors.New("not a regular file (a symlink?)")})
	}
	f, err := openRegular(root, name, info)
	if err != nil {
		return nil, full(err)
	}
	defer f.Close() // read-only; nothing to flush
	data, err := io.ReadAll(io.LimitReader(f, maxHeaderFile+1))
	if err != nil {
		return nil, full(err)
	}
	if len(data) > maxHeaderFile {
		return nil, full(&fs.PathError{Op: "read", Path: name, Err: fmt.Errorf("larger than %d KiB", maxHeaderFile>>10)})
	}
	return data, nil
}

// openRegular opens name and checks that it is still the regular file that
// info describes. It opens without blocking, so a FIFO swapped in after the
// Lstat can't hang it; the flag changes nothing for a regular file.
func openRegular(root *os.Root, name string, info fs.FileInfo) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if opened, err := f.Stat(); err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		_ = f.Close() // read-only; nothing to flush
		return nil, &fs.PathError{Op: "read", Path: name, Err: errors.New("changed while opening it")}
	}
	return f, nil
}

// parseHeader is the inverse of Header.comment.
func parseHeader(s string) (Header, error) {
	rest, ok := strings.CutPrefix(s, generated)
	if !ok {
		return Header{}, fmt.Errorf("%w: first line is not the generated-code marker", ErrNoHeader)
	}
	malformed := func(msg string) (Header, error) { return Header{}, fmt.Errorf("%w: %s", ErrMalformedHeader, msg) }
	var lines [3]string
	for i := range lines {
		if lines[i], rest, ok = strings.Cut(rest, "\n"); !ok {
			return malformed("header ends early")
		}
	}
	var h Header
	if h.Source, ok = strings.CutPrefix(lines[0], "# source: "); !ok {
		return malformed("missing # source: line")
	}
	if h.Digest, ok = strings.CutPrefix(lines[1], "# digest: "); !ok {
		return malformed("missing # digest: line")
	}
	cu, ok := strings.CutPrefix(lines[2], "# configupdater: ")
	cu, closed := strings.CutSuffix(cu, ")")
	i := strings.Index(cu, envSeparator)
	if !ok || !closed || i < 0 {
		return malformed("missing # configupdater: <namespace/name> (environment: <env>) line")
	}
	h.ConfigUpdater, h.Environment = cu[:i], cu[i+len(envSeparator):]
	if err := h.check(); err != nil {
		return Header{}, fmt.Errorf("%w: %w", ErrMalformedHeader, err)
	}
	return h, nil
}
