package manifest

import (
	"fmt"
	"path"
	"strings"

	"sigs.k8s.io/kustomize/api/types"
	"sigs.k8s.io/kustomize/kyaml/filesys"
	"sigs.k8s.io/yaml"
)

var kustomizationFiles = []string{"kustomization.yaml", "kustomization.yml", "Kustomization"}

// checkLocal requires every path in the kustomization in dir, and in every
// kustomization it reaches, to be a file or directory in the checkout.
// Kustomize fetches anything else over HTTP or with git, and has no option
// to turn that off, so an allowlist is the only safe check: a URL or a git
// reference is never a file in the in-memory copy of the checkout.
func checkLocal(fsys filesys.FileSystem, dir string, seen map[string]bool) error {
	if seen[dir] {
		return nil
	}
	seen[dir] = true
	file := ""
	for _, name := range kustomizationFiles {
		if fsys.Exists(path.Join(dir, name)) { // nosemgrep: use-filepath-join -- Kustomize file systems take slash paths on every OS
			file = path.Join(dir, name) // nosemgrep: use-filepath-join -- Kustomize file systems take slash paths on every OS
			break
		}
	}
	if file == "" {
		return fmt.Errorf("%s: no kustomization file", strings.TrimPrefix(dir, "/"))
	}
	data, err := fsys.ReadFile(file)
	if err != nil {
		return err
	}
	var k types.Kustomization
	if err := yaml.UnmarshalStrict(data, &k); err != nil {
		return fmt.Errorf("%s: %w", strings.TrimPrefix(file, "/"), err)
	}
	if len(k.HelmCharts) > 0 || len(k.HelmChartInflationGenerator) > 0 || k.HelmGlobals != nil {
		return fmt.Errorf("%s: Helm charts are fetched from outside the checkout and are not allowed", strings.TrimPrefix(file, "/"))
	}
	// Kustomize still reads the deprecated fields, so they must be checked too.
	for _, ref := range append(append(append([]string{}, k.Resources...), k.Components...), k.Bases...) { //nolint:staticcheck // see above
		full, err := localPath(fsys, file, ref)
		if err != nil {
			return err
		}
		if fsys.IsDir(full) {
			if err := checkLocal(fsys, full, seen); err != nil {
				return err
			}
		}
	}
	for _, ref := range filePaths(&k) {
		if _, err := localPath(fsys, file, ref); err != nil {
			return err
		}
	}
	return nil
}

// filePaths lists every other field that names a file, skipping inline
// content, which contains a newline.
func filePaths(k *types.Kustomization) []string {
	refs := append(append(append(append([]string{}, k.Crds...), k.Configurations...), k.Generators...), k.Transformers...)
	refs = append(refs, k.Validators...)
	refs = append(refs, k.OpenAPI["path"])
	for _, p := range append(append([]types.Patch{}, k.Patches...), k.PatchesJson6902...) { //nolint:staticcheck // still read by kustomize
		refs = append(refs, p.Path)
	}
	for _, p := range k.PatchesStrategicMerge { //nolint:staticcheck // still read by kustomize
		refs = append(refs, string(p))
	}
	for _, r := range k.Replacements {
		refs = append(refs, r.Path)
	}
	sources := make([]types.KvPairSources, 0, len(k.ConfigMapGenerator)+len(k.SecretGenerator))
	for _, g := range k.ConfigMapGenerator {
		sources = append(sources, g.KvPairSources)
	}
	for _, g := range k.SecretGenerator {
		sources = append(sources, g.KvPairSources)
	}
	for _, s := range sources {
		for _, f := range s.FileSources {
			refs = append(refs, f[strings.LastIndex(f, "=")+1:]) // [key=]path
		}
		refs = append(append(refs, s.EnvSources...), s.EnvSource)
	}
	var out []string
	for _, r := range refs {
		if r != "" && !strings.Contains(r, "\n") {
			out = append(out, r)
		}
	}
	return out
}

// localPath resolves ref against the directory of the kustomization file and
// requires it to exist in the checkout.
func localPath(fsys filesys.FileSystem, file, ref string) (string, error) {
	full := path.Join(path.Dir(file), ref) // nosemgrep: use-filepath-join -- Kustomize file systems take slash paths on every OS
	if path.IsAbs(ref) || strings.Contains(ref, "://") || !fsys.Exists(full) {
		return "", fmt.Errorf("%s: %q is not a file or directory in the checkout; remote and absolute paths are not allowed",
			strings.TrimPrefix(file, "/"), ref)
	}
	return full, nil
}
