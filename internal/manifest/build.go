package manifest

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"sigs.k8s.io/kustomize/api/krusty"
	"sigs.k8s.io/kustomize/api/resmap"
	"sigs.k8s.io/kustomize/kyaml/filesys"
	"sigs.k8s.io/yaml"
)

// ComponentDir is the directory ConfigUpdater owns inside each target.
const ComponentDir = "app-config"

// MaxCheckoutSize caps how much of the checkout is copied into memory.
const MaxCheckoutSize = 64 << 20

// Kustomize rejects a kustomization with no fields besides apiVersion and kind.
const emptyComponent = "apiVersion: kustomize.config.k8s.io/v1alpha1\nkind: Component\nresources: []\n"

var kustomizationNames = map[string]bool{"kustomization.yaml": true, "kustomization.yml": true, "Kustomization": true}

// Build builds dir, relative to root, with Kustomize. It works on an
// in-memory copy of root that leaves out .git and symlinks, rejects remote
// resources, and replaces dir/app-config with an empty Component, so the
// result is the base that ConfigUpdater adds to.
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
	return krusty.MakeKustomizer(krusty.MakeDefaultOptions()).Run(mem, target)
}

// copyCheckout copies the regular files under root into memory and checks
// every kustomization file for remote references. It reads through os.Root,
// so a symlink swapped in during the walk still can't reach outside root.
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
		data, err := r.ReadFile(p)
		if err != nil {
			return err
		}
		if total += int64(len(data)); total > MaxCheckoutSize {
			return fmt.Errorf("checkout is larger than %d MiB", MaxCheckoutSize>>20)
		}
		if kustomizationNames[d.Name()] {
			if err := rejectRemote(p, data); err != nil {
				return err
			}
		}
		memPath := path.Join("/", p)
		if err := mem.MkdirAll(path.Dir(memPath)); err != nil {
			return err
		}
		return mem.WriteFile(memPath, data)
	})
	return mem, err
}

// rejectRemote fails when a kustomization refers to anything outside the
// checkout: URLs, git references or Helm charts.
func rejectRemote(name string, data []byte) error {
	var k struct {
		Resources  []string `json:"resources"`
		Components []string `json:"components"`
		Bases      []string `json:"bases"`
		HelmCharts []any    `json:"helmCharts"`
	}
	if err := yaml.Unmarshal(data, &k); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if len(k.HelmCharts) > 0 {
		return fmt.Errorf("%s: helmCharts would fetch a remote chart; remote resources are not allowed", name)
	}
	for _, ref := range append(append(k.Resources, k.Components...), k.Bases...) {
		if isRemote(ref) {
			return fmt.Errorf("%s: %q is a remote resource; only files in the checkout are allowed", name, ref)
		}
	}
	return nil
}

func isRemote(ref string) bool {
	return strings.Contains(ref, "://") || strings.HasPrefix(ref, "git@") || strings.Contains(ref, "?ref=") ||
		strings.HasPrefix(ref, "github.com/") || strings.HasPrefix(ref, "gitlab.com/") || strings.HasPrefix(ref, "bitbucket.org/")
}
