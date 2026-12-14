package component

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var roundTrip = []Header{
	header,
	{Source: "registry.example.com/a/b:dev-1-abcdef1", ConfigUpdater: "ns/x", Environment: "dev"},
	{Source: "a (environment: b)", Digest: "sha256:01", ConfigUpdater: "ns/x (environment: y)", Environment: "prod"},
}

// writeComponent writes h with Write and returns the app-config directory.
func writeComponent(t testing.TB, h Header) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := Write(dir, h, []Patch{shard("shard-1", "-a=1")}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "app-config")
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
	file := func(content string) func(t *testing.T) string {
		return func(t *testing.T) string {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "kustomization.yaml"), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			return dir
		}
	}
	cases := map[string]func(t *testing.T) string{
		"missing dir":  func(t *testing.T) string { return filepath.Join(t.TempDir(), "app-config") },
		"missing file": func(t *testing.T) string { return t.TempDir() },
		"symlinked file": func(t *testing.T) string {
			dir := t.TempDir()
			if err := os.Symlink(filepath.Join(file(valid)(t), "kustomization.yaml"), filepath.Join(dir, "kustomization.yaml")); err != nil {
				t.Fatal(err)
			}
			return dir
		},
		"symlinked dir": func(t *testing.T) string {
			link := filepath.Join(t.TempDir(), "app-config")
			if err := os.Symlink(file(valid)(t), link); err != nil {
				t.Fatal(err)
			}
			return link
		},
		"wrong first line": file(strings.Replace(valid, "DO NOT EDIT", "edit freely", 1)),
		"missing digest":   file(strings.Replace(valid, "# digest: sha256:00\n", "", 1)),
		"non-ASCII value":  file(strings.Replace(valid, "dev)", "dév)", 1)),
		"oversized":        file(valid + strings.Repeat("#", maxHeaderFile)),
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadHeader(setup(t)); !errors.Is(err, ErrNoHeader) {
				t.Errorf("ReadHeader = %v, want ErrNoHeader", err)
			}
		})
	}
}

func FuzzReadHeader(f *testing.F) {
	for _, h := range roundTrip {
		f.Add([]byte(h.comment() + "kind: Component\n"))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "kustomization.yaml"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		h, err := ReadHeader(dir)
		if err != nil {
			return
		}
		if got, err := ReadHeader(writeComponent(t, h)); err != nil || got != h {
			t.Fatalf("re-read = %+v, %v; want %+v", got, err, h)
		}
	})
}
