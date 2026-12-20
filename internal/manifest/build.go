package manifest

import (
	"fmt"
	"io/fs"
	"os"
	"path"

	"sigs.k8s.io/kustomize/api/krusty"
	"sigs.k8s.io/kustomize/api/resmap"
	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// ComponentDir is the directory ConfigUpdater owns inside each target.
const ComponentDir = "app-config"

// maxCheckoutSize caps how much of the checkout is copied into memory.
const maxCheckoutSize = 64 << 20

// Kustomize rejects a kustomization with no fields besides apiVersion and kind.
const emptyComponent = "apiVersion: kustomize.config.k8s.io/v1alpha1\nkind: Component\nresources: []\n"

// Checkout is an in-memory copy of a GitOps checkout. It leaves out .git
// and symlinks, so builds can't read outside the checkout, and it is made
// once and reused for every target.
type Checkout struct {
	fs filesys.FileSystem
}

// Open copies the checkout at root into memory.
func Open(root string) (*Checkout, error) {
	mem, err := copyCheckout(root)
	if err != nil {
		return nil, err
	}
	return &Checkout{fs: mem}, nil
}

// Build builds dir with Kustomize, with dir/app-config replaced by an empty
// Component, so the result is the base that ConfigUpdater adds to. It
// refuses any path that isn't in the checkout (see checkLocal).
func (c *Checkout) Build(dir string) (resmap.ResMap, error) {
	return c.BuildWith(dir, map[string][]byte{"kustomization.yaml": []byte(emptyComponent)})
}

// BuildWith builds dir with dir/app-config holding exactly files.
func (c *Checkout) BuildWith(dir string, files map[string][]byte) (resmap.ResMap, error) {
	target := path.Join("/", dir)                // nosemgrep: use-filepath-join -- Kustomize file systems take slash paths on every OS
	component := path.Join(target, ComponentDir) // nosemgrep: use-filepath-join -- Kustomize file systems take slash paths on every OS
	if err := c.fs.RemoveAll(component); err != nil {
		return nil, err
	}
	if err := c.fs.MkdirAll(component); err != nil {
		return nil, err
	}
	for name, data := range files {
		if err := c.fs.WriteFile(path.Join(component, name), data); err != nil { // nosemgrep: use-filepath-join -- Kustomize file systems take slash paths on every OS
			return nil, err
		}
	}
	if err := checkLocal(c.fs, target, map[string]bool{}); err != nil {
		return nil, err
	}
	return krusty.MakeKustomizer(krusty.MakeDefaultOptions()).Run(c.fs, target)
}

// copyCheckout copies the regular files under root into memory. It reads
// through os.Root, so a symlink swapped in during the walk still can't reach
// outside root, and checks sizes before reading.
func copyCheckout(root string) (filesys.FileSystem, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	mem := filesys.MakeFsInMemory()
	var total int64
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil // directories are created with their files; symlinks are left out
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if total += info.Size(); total > maxCheckoutSize {
			return fmt.Errorf("checkout is larger than %d MiB", maxCheckoutSize>>20)
		}
		data, err := r.ReadFile(p)
		if err != nil {
			return err
		}
		memPath := path.Join("/", p) // nosemgrep: use-filepath-join -- Kustomize file systems take slash paths on every OS
		if err := mem.MkdirAll(path.Dir(memPath)); err != nil {
			return err
		}
		return mem.WriteFile(memPath, data)
	})
	return mem, err
}
