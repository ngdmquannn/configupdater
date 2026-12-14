package render

import (
	"os"
	"reflect"
	"testing"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/appconfig"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

func args(tmpl ...string) v1alpha1.Render {
	return v1alpha1.Render{As: v1alpha1.RenderArgs, ArgTemplate: tmpl}
}

func TestArgTemplates(t *testing.T) {
	cases := []struct {
		tmpl []string
		flag string
		want []string
	}{
		{[]string{"--{name}={value}"}, "cart-ttl", []string{"--cart-ttl=30m"}},
		{[]string{"-{name}={value}"}, "cart-ttl", []string{"-cart-ttl=30m"}},
		{[]string{"-D{name}={value}"}, "cart.ttl", []string{"-Dcart.ttl=30m"}},
		{[]string{"--var", "{name}={value}"}, "ARENA_ENV", []string{"--var", "ARENA_ENV=30m"}},
		{[]string{"--{name}", "{value}"}, "port", []string{"--port", "30m"}},
	}
	for _, c := range cases {
		out, vs := Workload(args(c.tmpl...), "api", appconfig.WorkloadConfig{Flags: map[string]string{c.flag: "30m"}})
		if len(vs) != 0 || !reflect.DeepEqual(out.Args, c.want) {
			t.Errorf("%v: args %q, violations %v; want %q", c.tmpl, out.Args, vs, c.want)
		}
	}
}

func TestShardedServerExample(t *testing.T) {
	data, err := os.ReadFile("../../examples/sharded-server/app-config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := appconfig.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	out, vs := Workload(args("--var", "{name}={value}"), "server", cfg.Merge("dev")["server"])
	want := []string{
		"--var", "ARENA_CHEATS=on", "--var", "ARENA_ENV=dev", "--var", "ARENA_LOADTEST=off",
		"--var", "ARENA_MATCH_TIMEOUT_MS=3000", "--var", "ARENA_PAYMENT_KEY=$(ARENA_PAYMENT_KEY)",
		"--var", "ARENA_SHARD_ID=$(ARENA_SHARD_ID)",
	}
	if len(vs) != 0 || !reflect.DeepEqual(out.Args, want) {
		t.Fatalf("args %q, violations %v; want %q", out.Args, vs, want)
	}
}

func TestEnvEntriesAreSorted(t *testing.T) {
	out, _ := Workload(args("--{name}={value}"), "api", appconfig.WorkloadConfig{Env: map[string]string{"B": "2", "A": "1"}})
	if want := []EnvVar{{"A", "1"}, {"B", "2"}}; !reflect.DeepEqual(out.Env, want) || out.Args != nil {
		t.Fatalf("output = %+v, want env %v and no args", out, want)
	}
}

func TestEnvMode(t *testing.T) {
	r := v1alpha1.Render{As: v1alpha1.RenderEnv, ArgTemplate: v1alpha1.DefaultArgTemplate}
	out, vs := Workload(r, "api", appconfig.WorkloadConfig{
		Flags: map[string]string{"FEATURE_X": "on"}, Env: map[string]string{"FEATURE_Y": "off"},
	})
	if len(vs) != 0 || out.Args != nil || !reflect.DeepEqual(out.Env, []EnvVar{{"FEATURE_X", "on"}, {"FEATURE_Y", "off"}}) {
		t.Fatalf("output %+v, violations %v", out, vs)
	}
	_, vs = Workload(r, "api", appconfig.WorkloadConfig{Flags: map[string]string{"LD_PRELOAD": "/x.so", "cart-ttl": "1"}})
	if got := ruleOf(vs); !reflect.DeepEqual(got, []string{validate.RuleReservedEnv, validate.RuleName}) {
		t.Fatalf("rules = %v, want reserved-env and name", got)
	}
	_, vs = Workload(r, "api", appconfig.WorkloadConfig{Passthrough: []string{"DB_PASSWORD"}})
	if got := ruleOf(vs); !reflect.DeepEqual(got, []string{validate.RulePassthrough}) {
		t.Fatalf("rules = %v, want passthrough", got)
	}
	_, vs = Workload(r, "api", appconfig.WorkloadConfig{Flags: map[string]string{"A": "1"}, Env: map[string]string{"A": "2"}})
	if got := ruleOf(vs); !reflect.DeepEqual(got, []string{validate.RuleEnvCollision}) {
		t.Fatalf("rules = %v, want env-collision", got)
	}
}

func ruleOf(vs []validate.Violation) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Rule)
	}
	return out
}

func TestValueCannotBecomeAFlag(t *testing.T) {
	w := appconfig.WorkloadConfig{Flags: map[string]string{"verbose": "--admin-api=true"}}
	_, vs := Workload(args("--{name}", "{value}"), "api", w)
	if got := ruleOf(vs); !reflect.DeepEqual(got, []string{validate.RuleValue}) {
		t.Fatalf("rules = %v, want value", got)
	}
	if _, vs := Workload(args("--{name}={value}"), "api", w); len(vs) != 0 {
		t.Fatalf("a dash inside --name=value is harmless, got %v", vs)
	}
}
