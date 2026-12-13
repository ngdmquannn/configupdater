package appconfig

import (
	"reflect"
	"strings"
	"testing"
)

const header = "apiVersion: configupdater.ngdmquannn.github.io/v1alpha1\nkind: AppConfig\n"

func mustParse(t *testing.T, doc string) *AppConfig {
	t.Helper()
	cfg, err := Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return cfg
}

// wantParseError fails unless Parse rejects doc with an error containing want.
func wantParseError(t *testing.T, doc, want string) {
	t.Helper()
	_, err := Parse([]byte(doc))
	if err == nil {
		t.Fatalf("Parse succeeded, want error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("Parse error = %q, want it to contain %q", err, want)
	}
}

func TestParseMinimal(t *testing.T) {
	cfg := mustParse(t, header+`
workloads:
  api:
    flags:
      cart-ttl: 30m
    env:
      FEATURE_GIFT_CARDS: "false"
    passthrough: [DB_PASSWORD]
`)
	api := cfg.Workloads["api"]
	if got := api.Flags["cart-ttl"]; got != "30m" {
		t.Errorf("cart-ttl = %q, want 30m", got)
	}
	if got := api.Env["FEATURE_GIFT_CARDS"]; got != "false" {
		t.Errorf("FEATURE_GIFT_CARDS = %q, want false", got)
	}
	if !reflect.DeepEqual(api.Passthrough, []string{"DB_PASSWORD"}) {
		t.Errorf("passthrough = %v, want [DB_PASSWORD]", api.Passthrough)
	}
}

func TestParseKeepsSourceText(t *testing.T) {
	cfg := mustParse(t, header+`
workloads:
  server:
    flags:
      A: on
      B: "on"
      C: 5000
      D: 30m
      E: yes
      F: 1e3
      G: ""
`)
	want := map[string]string{"A": "on", "B": "on", "C": "5000", "D": "30m", "E": "yes", "F": "1e3", "G": ""}
	if got := cfg.Workloads["server"].Flags; !reflect.DeepEqual(got, want) {
		t.Errorf("flags = %v, want %v", got, want)
	}
}

func TestParseRejectsDuplicateKeys(t *testing.T) {
	wantParseError(t, header+`
workloads:
  api:
    flags:
      checkout-v2: "true"
      checkout-v2: "false"
`, "checkout-v2")
}

func TestParseRejectsDocumentCount(t *testing.T) {
	cases := map[string]string{
		"empty":         "",
		"comment only":  "# nothing here\n",
		"separator":     "---\n",
		"two documents": header + "workloads: {api: {}}\n---\n" + header,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(doc)); err == nil {
				t.Fatal("Parse succeeded, want error")
			}
		})
	}
}

func TestParseRejectsAliases(t *testing.T) {
	wantParseError(t, header+`
workloads:
  api:
    flags: &shared
      a: "1"
  worker:
    flags: *shared
`, "alias")
}

func TestParseRejectsWrongKind(t *testing.T) {
	wantParseError(t, "apiVersion: v1\nkind: AppConfig\nworkloads: {api: {}}\n",
		"configupdater.ngdmquannn.github.io/v1alpha1")
	wantParseError(t, "apiVersion: configupdater.ngdmquannn.github.io/v1alpha1\nkind: ConfigMap\nworkloads: {api: {}}\n",
		"AppConfig")
}

func TestParseRejectsUnknownFields(t *testing.T) {
	wantParseError(t, header+"workload:\n  api: {}\n", "workload")
	wantParseError(t, header+"workloads:\n  api:\n    flag: {a: b}\n", "flag")
}

func TestParseRejectsNonScalarValue(t *testing.T) {
	wantParseError(t, header+"workloads:\n  api:\n    flags:\n      regions: [eu, us]\n", "regions")
	wantParseError(t, header+"workloads:\n  api:\n    env:\n      EMPTY:\n", "EMPTY")
}

func TestParseRejectsNoWorkloads(t *testing.T) {
	wantParseError(t, header, "workloads")
}

func TestParseRejectsOversize(t *testing.T) {
	doc := header + "workloads: {api: {}}\n#" + strings.Repeat("x", maxSize)
	wantParseError(t, doc, "64 KiB")
}

func TestParseRejectsInvalidUTF8(t *testing.T) {
	wantParseError(t, header+"workloads:\n  api:\n    flags:\n      a: \"\xff\xfe\"\n", "UTF-8")
}

func TestMerge(t *testing.T) {
	cfg := mustParse(t, header+`
workloads:
  api:
    flags: {checkout-v2: "false", cart-ttl: 30m}
    env: {FEATURE_X: "false"}
    passthrough: [DB_PASSWORD]
  worker:
    flags: {batch: "200"}
overrides:
  prod:
    api:
      flags: {checkout-v2: "true"}
      passthrough: []
`)
	prod := cfg.Merge("prod")
	wantAPI := WorkloadConfig{
		Flags:       map[string]string{"checkout-v2": "true", "cart-ttl": "30m"},
		Env:         map[string]string{"FEATURE_X": "false"},
		Passthrough: []string{},
	}
	if !reflect.DeepEqual(prod["api"], wantAPI) {
		t.Errorf("prod api = %+v, want %+v", prod["api"], wantAPI)
	}
	if !reflect.DeepEqual(prod["worker"], cfg.Workloads["worker"]) {
		t.Errorf("prod worker = %+v, want the defaults", prod["worker"])
	}
	if !reflect.DeepEqual(cfg.Merge(""), cfg.Workloads) {
		t.Errorf("Merge(\"\") = %+v, want the defaults", cfg.Merge(""))
	}
	if got := cfg.Workloads["api"].Flags["checkout-v2"]; got != "false" {
		t.Errorf("Merge changed the defaults: checkout-v2 = %q", got)
	}
	if got := cfg.Environments(); !reflect.DeepEqual(got, []string{"prod"}) {
		t.Errorf("Environments = %v, want [prod]", got)
	}
}
