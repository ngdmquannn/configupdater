package manifest

import (
	"testing"

	"github.com/ngdmquannn/configupdater/internal/render"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

func TestConflictsDashSpellings(t *testing.T) {
	for _, tmpl := range [][]string{{"--{name}={value}"}, {"-{name}={value}"}, {"--{name}", "{value}"}} {
		for _, base := range [][]string{{"-port"}, {"--port"}, {"-port=1"}, {"--port=1"}, {"-port", "1"}, {"--x", "-port", "1"}} {
			c := Container{Name: "api", Args: base}
			vs := Conflicts(c, tmpl, []string{"port"}, render.Output{})
			if len(vs) != 1 || vs[0].Key != "port" || vs[0].Rule != validate.RuleDuplicate {
				t.Errorf("template %q, base %q: violations %v, want one duplicate for port", tmpl, base, vs)
			}
		}
		if vs := Conflicts(Container{Args: []string{"--portal=1", "-p"}}, tmpl, []string{"port"}, render.Output{}); len(vs) != 0 {
			t.Errorf("template %q: similar names reported as duplicates: %v", tmpl, vs)
		}
	}
}

func TestConflictsOtherTemplates(t *testing.T) {
	cases := []struct {
		tmpl, base []string
		dup        bool
	}{
		{[]string{"--var", "{name}={value}"}, []string{"--var", "ARENA_ENV=dev"}, true},
		{[]string{"--var", "{name}={value}"}, []string{"--other", "ARENA_ENV=dev"}, false},
		{[]string{"--var", "{name}={value}"}, []string{"--var", "ARENA_ENVX=1"}, false},
		{[]string{"-D{name}={value}"}, []string{"-DARENA_ENV=prod"}, true},
		{[]string{"-D{name}={value}"}, []string{"-DARENA_ENV_X=prod"}, false},
	}
	for _, c := range cases {
		vs := Conflicts(Container{Args: c.base}, c.tmpl, []string{"ARENA_ENV"}, render.Output{})
		if (len(vs) == 1) != c.dup {
			t.Errorf("template %q, base %q: violations %v, want duplicate=%v", c.tmpl, c.base, vs, c.dup)
		}
	}
}

func TestConflictsEnv(t *testing.T) {
	c := Container{Name: "api", Env: []string{"MODE"}, Refs: []string{"DB_URL"}}
	out := render.Output{Env: []render.EnvVar{{Name: "MODE", Value: "x"}, {Name: "DB_URL", Value: "y"}, {Name: "OK", Value: "z"}}}
	vs := Conflicts(c, []string{"--{name}={value}"}, nil, out)
	if len(vs) != 2 || vs[0].Key != "DB_URL" || vs[0].Rule != validate.RuleEnvCollision || vs[1].Key != "MODE" || vs[1].Rule != validate.RuleDuplicate {
		t.Fatalf("violations = %v, want DB_URL collision and MODE duplicate", vs)
	}
}

func TestConflictsChecksCommand(t *testing.T) {
	c := Container{Name: "api", Command: []string{"/srv", "--port=8080"}}
	vs := Conflicts(c, []string{"--{name}={value}"}, []string{"port"}, render.Output{})
	if len(vs) != 1 || vs[0].Key != "port" {
		t.Fatalf("violations = %v, want port, set in the base command", vs)
	}
}
