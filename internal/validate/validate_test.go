package validate

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/ngdmquannn/configupdater/internal/appconfig"
)

// wantRule fails unless w yields exactly one violation, with the given rule.
func wantRule(t *testing.T, w appconfig.WorkloadConfig, want string) {
	t.Helper()
	vs := Workload("api", w)
	if len(vs) != 1 || vs[0].Rule != want {
		t.Fatalf("violations = %v, want one with rule %q", vs, want)
	}
}

func wantClean(t *testing.T, w appconfig.WorkloadConfig) {
	t.Helper()
	if vs := Workload("api", w); len(vs) != 0 {
		t.Fatalf("violations = %v, want none", vs)
	}
}

func flags(kv ...string) appconfig.WorkloadConfig {
	return appconfig.WorkloadConfig{Flags: pairs(kv)}
}

func env(kv ...string) appconfig.WorkloadConfig {
	return appconfig.WorkloadConfig{Env: pairs(kv)}
}

func pairs(kv []string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func TestNames(t *testing.T) {
	for _, w := range []appconfig.WorkloadConfig{
		flags("-shutdown-timeout", "30s"),
		flags("--debug", "true"),
		flags("bad name", "x"),
		env("1VAR", "x"),
		env("FEATURE-X", "x"),
		{Passthrough: []string{"$(X)"}},
	} {
		wantRule(t, w, "name")
	}
	wantClean(t, appconfig.WorkloadConfig{
		Flags:       pairs([]string{"checkout-v2", "true", "cart.ttl", "30m", "ARENA_ENV", "dev"}),
		Env:         pairs([]string{"FEATURE_X", "1", "_PRIVATE", "1"}),
		Passthrough: []string{"ARENA_PAYMENT_KEY"},
	})
}

func TestLeadingDashMessage(t *testing.T) {
	vs := Workload("api", flags("-shutdown-timeout", "30s"))
	if len(vs) != 1 || !strings.Contains(vs[0].Message, "shutdown-timeout") {
		t.Fatalf("violations = %v, want a message naming shutdown-timeout", vs)
	}
}

func TestValues(t *testing.T) {
	for name, value := range map[string]string{
		"too long":  strings.Repeat("a", 257),
		"tab":       "a\tb",
		"newline":   "a\nb",
		"bidi":      "a\u202eb",
		"isolate":   "a\u2066b",
		"reference": "$(DB_PASSWORD)",
	} {
		t.Run(name, func(t *testing.T) { wantRule(t, flags("a", value), "value") })
	}
	wantClean(t, flags("a", strings.Repeat("a", 256)))
	wantClean(t, flags("a", "$HOME and (parens)"))
	wantRule(t, env("A", "a\x00b"), "value")
}

func TestLimit(t *testing.T) {
	w := appconfig.WorkloadConfig{Flags: map[string]string{}, Env: map[string]string{}}
	for i := 0; i < 40; i++ {
		w.Flags[fmt.Sprintf("f%d", i)] = "1"
	}
	for i := 0; i < 20; i++ {
		w.Env[fmt.Sprintf("E%d", i)] = "1"
	}
	w.Passthrough = []string{"P1", "P2", "P3", "P4"}
	wantClean(t, w)
	w.Passthrough = append(w.Passthrough, "P5")
	wantRule(t, w, "limit")
}

func TestReservedEnvIsCaseInsensitive(t *testing.T) {
	for _, name := range []string{
		"http_proxy", "HTTPS_PROXY", "LD_PRELOAD", "ld_library_path", "DYLD_INSERT_LIBRARIES",
		"SSL_CERT_FILE", "java_tool_options", "JDK_JAVA_OPTIONS", "_JAVA_OPTIONS",
		"NODE_OPTIONS", "GODEBUG", "PATH", "home",
	} {
		t.Run(name, func(t *testing.T) { wantRule(t, env(name, "x"), "reserved-env") })
	}
	wantClean(t, env("FEATURE_X", "x", "PROXY_MODE", "x", "HOMEPAGE", "x"))
}

func TestReservedEnvOnlyAppliesToEnv(t *testing.T) {
	wantClean(t, flags("PATH", "/srv"))
}

func TestCredentials(t *testing.T) {
	for _, value := range []string{
		"glpat-" + strings.Repeat("x", 20),
		"ghp_" + strings.Repeat("x", 36),
		"github_pat_" + strings.Repeat("x", 30),
		"xoxb-123-456",
		"AKIA" + strings.Repeat("A", 16),
		"-----BEGIN RSA PRIVATE KEY-----",
		"-----BEGIN OPENSSH PRIVATE KEY-----",
	} {
		t.Run(value[:8], func(t *testing.T) { wantRule(t, flags("token", value), "credential") })
	}
	wantClean(t, flags("mode", "ghp", "region", "AKIA"))
}

const header = "apiVersion: configupdater.ngdmquannn.github.io/v1alpha1\nkind: AppConfig\n"

func parse(t *testing.T, doc string) *appconfig.AppConfig {
	t.Helper()
	cfg, err := appconfig.Parse([]byte(header + doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return cfg
}

func TestOverrideForUnknownWorkload(t *testing.T) {
	vs := AppConfig(parse(t, `
workloads:
  api: {flags: {a: "1"}}
overrides:
  prod:
    apii: {flags: {a: "2"}}
`))
	want := []Violation{{Environment: "prod", Workload: "apii", Rule: "unknown-workload",
		Message: "override for a container that is not in workloads"}}
	if !reflect.DeepEqual(vs, want) {
		t.Fatalf("violations = %v, want %v", vs, want)
	}
}

func TestDefaultsAreReportedOnce(t *testing.T) {
	vs := AppConfig(parse(t, `
workloads:
  api: {env: {PATH: /bin}}
overrides:
  prod:
    api: {flags: {a: "2"}}
`))
	if len(vs) != 1 || vs[0].Environment != "" {
		t.Fatalf("violations = %v, want one, for the defaults", vs)
	}
}

func TestViolationsAreSorted(t *testing.T) {
	vs := AppConfig(parse(t, `
workloads:
  worker: {flags: {-b: "1"}}
  api: {flags: {-z: "1", -a: "1"}}
overrides:
  prod:
    api: {env: {HOME: /root}}
`))
	var got []string
	for _, v := range vs {
		got = append(got, v.Environment+"/"+v.Workload+"/"+v.Key)
	}
	want := []string{"/api/-a", "/api/-z", "/worker/-b", "prod/api/HOME"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestViolationString(t *testing.T) {
	cases := map[string]Violation{
		"defaults/api/PATH: reserved":   {Workload: "api", Key: "PATH", Message: "reserved"},
		"prod/api: too many":            {Environment: "prod", Workload: "api", Message: "too many"},
		"prod/api/checkout-v2: invalid": {Environment: "prod", Workload: "api", Key: "checkout-v2", Message: "invalid"},
	}
	for want, v := range cases {
		if got := v.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}

func TestDuplicatePassthrough(t *testing.T) {
	wantRule(t, appconfig.WorkloadConfig{Passthrough: []string{"DB_PASSWORD", "DB_PASSWORD"}}, "name")
}

func TestAppConfigSelectedEnvironments(t *testing.T) {
	cfg := parse(t, `
workloads:
  api: {flags: {a: "1"}}
overrides:
  prod: {api: {env: {PATH: /bin}}}
  staging: {api: {env: {HOME: /root}}}
`)
	vs := AppConfig(cfg, "prod")
	if len(vs) != 1 || vs[0].Environment != "prod" {
		t.Fatalf("violations = %v, want only the prod one", vs)
	}
}
