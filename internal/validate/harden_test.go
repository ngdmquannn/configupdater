package validate

import (
	"strings"
	"testing"

	"github.com/ngdmquannn/configupdater/internal/appconfig"
)

func TestEnvCollidesWithPassthrough(t *testing.T) {
	wantRule(t, appconfig.WorkloadConfig{
		Env:         map[string]string{"PAYMENT_KEY": "x"},
		Passthrough: []string{"PAYMENT_KEY"},
	}, RuleEnvCollision)
}

func TestInvisibleCharacters(t *testing.T) {
	for _, r := range []rune{0x200b, 0xfeff, 0x2060, 0x00ad, 0x2028, 0x2029, 0xe0041} {
		t.Run(string(r), func(t *testing.T) { wantRule(t, flags("a", "tr"+string(r)+"ue"), "value") })
	}
	wantClean(t, flags("greeting", "xin ch"+string(rune(0xe0))+"o", "city", "Z"+string(rune(0xfc))+"rich"))
}

func TestLineBreakMessage(t *testing.T) {
	vs := Workload("api", flags("a", "line one\n"))
	if len(vs) != 1 || !strings.Contains(vs[0].Message, "line break") {
		t.Fatalf("violations = %v, want a line break message", vs)
	}
}

func TestCredentialsInsideValues(t *testing.T) {
	for _, value := range []string{
		"Bearer glpat-" + strings.Repeat("x", 20),
		"token=ghp_" + strings.Repeat("x", 36),
		"gldt-" + strings.Repeat("x", 20),
		"glrt-" + strings.Repeat("x", 20),
		"npm_" + strings.Repeat("x", 36),
		"sk_test_" + strings.Repeat("x", 24),
		"AIza" + strings.Repeat("x", 35),
		"xapp-1-abc",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl",
	} {
		t.Run(value[:6], func(t *testing.T) { wantRule(t, flags("token", value), "credential") })
	}
	wantClean(t, flags("mode", "npm", "url", "https://example.com/ghp"))
}

func TestReservedEnvExtra(t *testing.T) {
	for _, name := range []string{"GLIBC_TUNABLES", "SSLKEYLOGFILE", "BASH_ENV", "PYTHONPATH", "PYTHONSTARTUP",
		"PERL5OPT", "RUBYOPT", "NODE_EXTRA_CA_CERTS", "GCONV_PATH"} {
		t.Run(name, func(t *testing.T) { wantRule(t, env(name, "x"), "reserved-env") })
	}
}

func TestViolationStringQuotesUnsafeText(t *testing.T) {
	v := Violation{Workload: "api", Key: "a\n::error file=x::forged", Message: "bad"}
	got := v.String()
	if strings.ContainsAny(got, "\n\x1b") || !strings.Contains(got, `"a\n::error file=x::forged"`) {
		t.Fatalf("String() = %q, want the key quoted on one line", got)
	}
}

func TestNameErrors(t *testing.T) {
	if FlagNameError("checkout-v2") != nil || EnvNameError("FEATURE_X") != nil {
		t.Error("valid names reported as errors")
	}
	if FlagNameError("-port") == nil || EnvNameError("FEATURE-X") == nil {
		t.Error("invalid names accepted")
	}
}

func TestEnvEntry(t *testing.T) {
	if vs := EnvEntry("api", "FEATURE_X", "on"); len(vs) != 0 {
		t.Errorf("EnvEntry(FEATURE_X) = %v, want none", vs)
	}
	if vs := EnvEntry("api", "ld_preload", "/x.so"); len(vs) != 1 || vs[0].Rule != RuleReservedEnv {
		t.Errorf("EnvEntry(ld_preload) = %v, want reserved-env", vs)
	}
}

func TestFlagAndPassthroughWithTheSameName(t *testing.T) {
	wantRule(t, appconfig.WorkloadConfig{
		Flags:       map[string]string{"ARENA_KEY": "x"},
		Passthrough: []string{"ARENA_KEY"},
	}, RuleName)
}
