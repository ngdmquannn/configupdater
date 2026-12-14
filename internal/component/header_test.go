package component

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ngdmquannn/configupdater/internal/manifest"
)

var roundTrip = []Header{
	header,
	{Source: "registry.example.com/a/b:dev-1-abcdef1", ConfigUpdater: "ns/x", Environment: "dev"},
	{Source: "a (environment: b)", Digest: "sha256:01", ConfigUpdater: "ns/x (environment: y)", Environment: "prod"},
}

// writeComponent writes h with Write and returns the target directory.
func writeComponent(t *testing.T, h Header) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := Write(dir, h, []Patch{shard("shard-1", "-a=1")}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReadHeaderRoundTrip(t *testing.T) {
	for _, want := range roundTrip {
		got, err := ReadHeader(writeComponent(t, want))
		if err != nil || got != want {
			t.Errorf("ReadHeader = %+v, %v; want %+v", got, err, want)
		}
	}
}

func TestReadHeaderErrors(t *testing.T) {
	valid := header.comment() + "kind: Component\n"
	component := func(t *testing.T, dir string) string {
		c := filepath.Join(dir, manifest.ComponentDir)
		if err := os.Mkdir(c, 0o750); err != nil {
			t.Fatal(err)
		}
		return c
	}
	file := func(content string) func(t *testing.T) string {
		return func(t *testing.T) string {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(component(t, dir), "kustomization.yaml"), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			return dir
		}
	}
	cases := []struct {
		name  string
		setup func(t *testing.T) string
		want  error
		msg   string
	}{
		{"missing dir", func(t *testing.T) string { return filepath.Join(t.TempDir(), "shard-1") }, ErrNoHeader, "no such file"},
		{"missing component", func(t *testing.T) string { return t.TempDir() }, ErrNoHeader, "app-config: no such file"},
		{"missing file", func(t *testing.T) string {
			dir := t.TempDir()
			component(t, dir)
			return dir
		}, ErrNoHeader, "kustomization.yaml: no such file"},
		{"symlinked file", func(t *testing.T) string {
			dir := t.TempDir()
			regular := filepath.Join(file(valid)(t), manifest.ComponentDir, "kustomization.yaml")
			if err := os.Symlink(regular, filepath.Join(component(t, dir), "kustomization.yaml")); err != nil {
				t.Fatal(err)
			}
			return dir
		}, ErrMalformedHeader, "kustomization.yaml: not a regular file"},
		{"symlinked component", func(t *testing.T) string {
			dir := t.TempDir()
			if err := os.Symlink(filepath.Join(file(valid)(t), manifest.ComponentDir), filepath.Join(dir, manifest.ComponentDir)); err != nil {
				t.Fatal(err)
			}
			return dir
		}, ErrMalformedHeader, "app-config: not a directory"},
		{"wrong first line", file(strings.Replace(valid, "DO NOT EDIT", "edit freely", 1)), ErrNoHeader, "generated-code marker"},
		{"missing digest", file(strings.Replace(valid, "# digest: sha256:00\n", "", 1)), ErrMalformedHeader, "missing # digest: line"},
		{"non-ASCII value", file(strings.Replace(valid, "dev)", "d\u00e9v)", 1)), ErrMalformedHeader, "U+00E9"},
		{"oversized", file(valid + strings.Repeat("#", maxHeaderFile)), ErrMalformedHeader, "larger than 64 KiB"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := c.setup(t)
			_, err := ReadHeader(dir)
			if !errors.Is(err, c.want) || !strings.Contains(fmt.Sprint(err), c.msg) {
				t.Fatalf("ReadHeader = %v, want %v with %q", err, c.want, c.msg)
			}
			if n := strings.Count(err.Error(), dir); n != 1 {
				t.Errorf("error names %s %d times, want once: %v", dir, n, err)
			}
		})
	}
}

func FuzzReadHeader(f *testing.F) {
	for _, h := range roundTrip {
		f.Add(h.comment() + "kind: Component\n")
	}
	f.Fuzz(func(t *testing.T, s string) {
		h, err := parseHeader(s)
		if err == nil && !strings.HasPrefix(s, h.comment()) {
			t.Fatalf("parseHeader(%q) = %+v, which renders as %q", s, h, h.comment())
		}
	})
}
