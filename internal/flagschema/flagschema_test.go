package flagschema

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ngdmquannn/configupdater/internal/appconfig"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

func mustParse(t *testing.T, doc string) *Schema {
	t.Helper()
	s, err := Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return s
}

func TestParse(t *testing.T) {
	s := mustParse(t, `{"flags": ["a"], "env": ["B"]}`)
	if !reflect.DeepEqual(s, &Schema{Flags: []string{"a"}, Env: []string{"B"}}) {
		t.Errorf("schema = %+v", s)
	}
	for doc, want := range map[string]string{
		`{"flagz": []}`:              "flagz",
		`{"flags": ["a", "a"]}`:      `"a"`,
		`{"flags": []} {"env": []}`:  "one JSON object",
		`not json`:                   "invalid",
		`{"flags": [1]}`:             "string",
		"{\"flags\": [\"a\"]}\n\n  ": "", // trailing space is fine
	} {
		_, err := Parse([]byte(doc))
		switch {
		case want == "" && err != nil:
			t.Errorf("Parse(%q) = %v, want success", doc, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("Parse(%q) = %v, want error containing %q", doc, err, want)
		}
	}
}

func TestCheckMissingFlag(t *testing.T) {
	s := mustParse(t, `{"flags": ["cart-ttl"]}`)
	w := appconfig.WorkloadConfig{Flags: map[string]string{"checkout-v2": "true", "cart-ttl": "30m"}}
	got := Check(s, "prod", "api", w)
	want := []validate.Violation{{Environment: "prod", Workload: "api", Key: "checkout-v2", Rule: validate.RuleSchema,
		Message: "flag is not in the image's flag schema"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Check = %v, want %v", got, want)
	}
}

func TestCheckPassthroughUsesFlags(t *testing.T) {
	w := appconfig.WorkloadConfig{Passthrough: []string{"ARENA_PAYMENT_KEY"}}
	if got := Check(mustParse(t, `{"env": ["ARENA_PAYMENT_KEY"]}`), "", "server", w); len(got) != 1 {
		t.Errorf("Check = %v, want one violation", got)
	}
	if got := Check(mustParse(t, `{"flags": ["ARENA_PAYMENT_KEY"]}`), "", "server", w); len(got) != 0 {
		t.Errorf("Check = %v, want none", got)
	}
}

func TestCheckEnv(t *testing.T) {
	w := appconfig.WorkloadConfig{Env: map[string]string{"FEATURE_GIFT_CARDS": "true"}}
	got := Check(mustParse(t, `{"flags": ["FEATURE_GIFT_CARDS"]}`), "", "api", w)
	if len(got) != 1 || got[0].Key != "FEATURE_GIFT_CARDS" || !strings.Contains(got[0].Message, "env") {
		t.Errorf("Check = %v, want one env violation", got)
	}
}

func TestCheckClean(t *testing.T) {
	s := mustParse(t, `{"flags": ["a", "P"], "env": ["E"]}`)
	w := appconfig.WorkloadConfig{
		Flags:       map[string]string{"a": "1"},
		Env:         map[string]string{"E": "1"},
		Passthrough: []string{"P"},
	}
	if got := Check(s, "", "api", w); len(got) != 0 {
		t.Errorf("Check = %v, want none", got)
	}
}
