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

// Build builds dir, relative to root, with Kustomize. It works on an
// in-memory copy of root that leaves out .git and symlinks, refuses any path
// that isn't in the checkout (see checkLocal), and replaces dir/app-config
// with an empty Component, so the result is the base that ConfigUpdater adds
// to.
func Build(root, dir string) (resmap.ResMap, error) {
	mem, err := copyCheckout(root)
	if err != nil {
		return nil, err
	}
	target := path.Join("/", dir)
	component := path.Join(target, ComponentDir)
	if err := mem.RemoveAll(component); err != nil {
		return nil, err
	}
	if err := mem.MkdirAll(component); err != nil {
		return nil, err
	}
	if err := mem.WriteFile(path.Join(component, "kustomization.yaml"), []byte(emptyComponent)); err != nil {
		return nil, err
	}
	if err := checkLocal(mem, target, map[string]bool{}); err != nil {
		return nil, err
	}
	return krusty.MakeKustomizer(krusty.MakeDefaultOptions()).Run(mem, target)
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
		memPath := path.Join("/", p)
		if err := mem.MkdirAll(path.Dir(memPath)); err != nil {
			return err
		}
		return mem.WriteFile(memPath, data)
	})
	return mem, err
}
