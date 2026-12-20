package manifest

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"

	"sigs.k8s.io/kustomize/api/resmap"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/names"
)

// Container is one selected container in the built output: where it is and
// what the base manifest already sets.
type Container struct {
	Kind    string   // workload kind
	Name    string   // workload name
	Index   int      // position in the containers list ContainersPath names
	Command []string // base command
	Args    []string // base arguments
	Env     []string // base env names
	Refs    []string // every $(NAME) in command, args and env values, sorted
	Image   string
}

var refRE = regexp.MustCompile(`\$\(([A-Za-z_][A-Za-z0-9_]*)\)`)

// Workloads returns the container w selects in every matching workload,
// sorted by workload name. Matching no workload, or a workload without the
// container, is an error.
func Workloads(rm resmap.ResMap, w v1alpha1.Workload) ([]Container, error) {
	var out []Container
	for _, r := range rm.Resources() {
		if r.GetKind() != w.Kind || !nameMatches(w, r.GetName()) {
			continue
		}
		// The name becomes part of a patch file name.
		if err := names.Subdomain(w.Kind, r.GetName()); err != nil {
			return nil, err
		}
		obj, err := r.Map()
		if err != nil {
			return nil, err
		}
		c, err := findContainer(obj, w.Kind, w.Container)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", w.Kind, r.GetName(), err)
		}
		c.Kind, c.Name = w.Kind, r.GetName()
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no %s matches %q", w.Kind, cmp.Or(w.Name, w.NameSelector))
	}
	slices.SortFunc(out, func(a, b Container) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func nameMatches(w v1alpha1.Workload, name string) bool {
	if w.Name != "" {
		return w.Name == name
	}
	ok, _ := path.Match(w.NameSelector, name) // validated when the ConfigUpdater is loaded
	return ok
}

func findContainer(obj map[string]any, kind, name string) (Container, error) {
	keys, ok := ContainersPath(kind)
	if !ok {
		return Container{}, fmt.Errorf("kind %q has no containers path", kind)
	}
	containers, _ := dig(obj, keys...).([]any)
	for i, item := range containers {
		m, _ := item.(map[string]any)
		if m["name"] != name {
			continue
		}
		c := Container{Index: i, Command: stringList(m["command"]), Args: stringList(m["args"])}
		c.Image, _ = m["image"].(string)
		refs := map[string]bool{}
		addRefs := func(values []string) {
			for _, v := range values {
				for _, sub := range refRE.FindAllStringSubmatch(v, -1) {
					refs[sub[1]] = true
				}
			}
		}
		addRefs(c.Command)
		addRefs(c.Args)
		envs, _ := m["env"].([]any)
		for _, e := range envs {
			em, _ := e.(map[string]any)
			if n, ok := em["name"].(string); ok {
				c.Env = append(c.Env, n)
			}
			if v, ok := em["value"].(string); ok {
				addRefs([]string{v})
			}
		}
		for ref := range refs {
			c.Refs = append(c.Refs, ref)
		}
		slices.Sort(c.Refs)
		return c, nil
	}
	return Container{}, fmt.Errorf("no container named %q", name)
}

// dig follows keys through nested maps and returns nil when one is missing.
func dig(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// stringList converts a YAML list of strings, ignoring anything else.
func stringList(v any) []string {
	items, _ := v.([]any)
	var out []string
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
