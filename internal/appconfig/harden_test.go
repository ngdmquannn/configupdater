package appconfig

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseRejectsBadKeys(t *testing.T) {
	cases := map[string]string{
		"path workload":    "workloads:\n  ../../x: {}\n",
		"uppercase":        "workloads:\n  API: {}\n",
		"bidi workload":    "workloads:\n  \"api\u202e\": {}\n",
		"null workload":    "workloads:\n  ~: {}\n",
		"null environment": "workloads:\n  api: {}\noverrides:\n  ~: {api: {}}\n",
		"bad environment":  "workloads:\n  api: {}\noverrides:\n  Prod_1: {api: {}}\n",
		"null flag key":    "workloads:\n  api:\n    flags:\n      ~: x\n",
		"empty flag key":   "workloads:\n  api:\n    flags:\n      \"\": x\n",
		"long workload":    "workloads:\n  " + strings.Repeat("a", 64) + ": {}\n",
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(header + doc)); err == nil {
				t.Fatal("Parse succeeded, want error")
			}
		})
	}
	mustParse(t, header+"workloads:\n  api-v2: {}\noverrides:\n  prod-eu: {api-v2: {}}\n")
}

func TestParseRejectsMergeKey(t *testing.T) {
	wantParseError(t, header+"workloads:\n  api:\n    flags: {<<: {a: \"1\"}, a: \"2\"}\n", "merge")
}

func TestParseRejectsTags(t *testing.T) {
	wantParseError(t, header+"workloads:\n  api:\n    flags:\n      a: !!binary aGVsbG8=\n", "tag")
	wantParseError(t, header+"workloads:\n  api:\n    flags:\n      a: !custom x\n", "tag")
	cfg := mustParse(t, header+"workloads:\n  api:\n    flags:\n      since: 2024-01-01\n      ratio: 0.5\n")
	if got := cfg.Workloads["api"].Flags["since"]; got != "2024-01-01" {
		t.Errorf("since = %q, want 2024-01-01", got)
	}
}

func TestParseLimits(t *testing.T) {
	var flags, workloads, envs strings.Builder
	for i := 0; i <= MaxEntries; i++ {
		fmt.Fprintf(&flags, "      f%d: \"1\"\n", i)
	}
	for i := 0; i <= MaxWorkloads; i++ {
		fmt.Fprintf(&workloads, "  w%d: {}\n", i)
	}
	for i := 0; i <= MaxEnvironments; i++ {
		fmt.Fprintf(&envs, "  e%d: {api: {}}\n", i)
	}
	wantParseError(t, header+"workloads:\n  api:\n    flags:\n"+flags.String(), "limit is 64")
	wantParseError(t, header+"workloads:\n"+workloads.String(), "limit is 64")
	wantParseError(t, header+"workloads:\n  api: {}\noverrides:\n"+envs.String(), "limit is 64")
}

func TestParseErrorsAreReadable(t *testing.T) {
	_, err := Parse([]byte(header + "workloads:\n  api:\n    flgs: {a: \"1\"}\n    envv: {B: \"1\"}\n"))
	if err == nil {
		t.Fatal("Parse succeeded, want error")
	}
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != 2 {
		t.Fatalf("error = %q, want one line per unknown field", err)
	}
	for _, l := range lines {
		if !strings.HasPrefix(l, "line ") || strings.Contains(l, "appconfig.") || strings.Contains(l, "yaml:") {
			t.Errorf("line %q should start with the line number and hide Go types", l)
		}
	}
}

func TestParseRootMustBeMapping(t *testing.T) {
	wantParseError(t, "---\n", "mapping")
	wantParseError(t, "- a\n- b\n", "mapping")
}

func TestParseAllowsTrailingSeparator(t *testing.T) {
	mustParse(t, header+"workloads: {api: {}}\n---\n")
}

func TestParseErrorsAreDeterministic(t *testing.T) {
	doc := header + "workloads:\n  a: {flags: {x: [1]}}\n  b: {flags: {y: [1]}}\n  c: {flags: {z: [1]}}\n"
	_, first := Parse([]byte(doc))
	for i := 0; i < 20; i++ {
		if _, err := Parse([]byte(doc)); err.Error() != first.Error() {
			t.Fatalf("error changed between runs: %q then %q", first, err)
		}
	}
}
