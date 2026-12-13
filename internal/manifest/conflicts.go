package manifest

import (
	"slices"
	"strings"

	"github.com/ngdmquannn/configupdater/internal/render"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

// Conflicts reports what the rendered output would add on top of something
// the base container already sets. argNames are the flag and passthrough
// names rendered with tmpl; out.Env are the env entries to add. The
// controller only adds, so:
//   - a flag already in the base command or args is a duplicate; with a dash
//     template every spelling counts (-name, --name, -name=v, --name=v,
//     -name v), because Go's flag package accepts all of them and keeps
//     the last value
//   - an env name already in the base env is a duplicate
//   - an env name used as $(NAME) anywhere in the container is a collision
func Conflicts(c Container, tmpl []string, argNames []string, out render.Output) []validate.Violation {
	var vs []validate.Violation
	add := func(key, rule, msg string) {
		vs = append(vs, validate.Violation{Workload: c.Name, Key: key, Rule: rule, Message: msg})
	}
	m := newArgMatcher(tmpl)
	for _, name := range argNames {
		// The command can carry flags too, and the last value wins.
		if m.present(c.Args, name) || m.present(c.Command, name) {
			add(name, validate.RuleDuplicate, "flag is already set in the base command or arguments")
		}
	}
	for _, e := range out.Env {
		switch {
		case slices.Contains(c.Env, e.Name):
			add(e.Name, validate.RuleDuplicate, "env name is already set in the base container")
		case slices.Contains(c.Refs, e.Name):
			add(e.Name, validate.RuleEnvCollision, "env name is referenced as $("+e.Name+") in the base container")
		}
	}
	validate.Sort(vs)
	return vs
}

// argMatcher recognises a flag in base arguments by the shape of argTemplate:
// the literal tokens before the {name} token, the text before {name} in it,
// and the text between {name} and {value} ("" when {value} is the next token).
type argMatcher struct {
	before         []string
	prefix, suffix string
}

func newArgMatcher(tmpl []string) argMatcher {
	for k, tok := range tmpl {
		i := strings.Index(tok, "{name}")
		if i < 0 {
			continue
		}
		rest := tok[i+len("{name}"):]
		if j := strings.Index(rest, "{value}"); j >= 0 {
			rest = rest[:j]
		}
		return argMatcher{before: tmpl[:k], prefix: tok[:i], suffix: rest}
	}
	return argMatcher{} // the API rejects templates without {name}
}

func (m argMatcher) present(args []string, name string) bool {
	if len(m.before) == 0 && (m.prefix == "-" || m.prefix == "--") {
		for _, a := range args {
			for _, dash := range []string{"-", "--"} {
				if a == dash+name || strings.HasPrefix(a, dash+name+"=") {
					return true
				}
			}
		}
		return false
	}
	for i, a := range args {
		rest, ok := strings.CutPrefix(a, m.prefix+name)
		if !ok || (m.suffix == "" && rest != "") || !strings.HasPrefix(rest, m.suffix) {
			continue
		}
		if i >= len(m.before) && slices.Equal(args[i-len(m.before):i], m.before) {
			return true
		}
	}
	return false
}
