package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLintClean(t *testing.T) {
	code, stdout, stderr := runCmd(t, "lint", "testdata/clean.yaml")
	if code != exitOK || stdout != "" || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 0 and no output", code, stdout, stderr)
	}
}

func TestLintViolations(t *testing.T) {
	code, stdout, _ := runCmd(t, "lint", "testdata/violations.yaml")
	if code != exitViolations {
		t.Errorf("exit code = %d, want %d", code, exitViolations)
	}
	want := []string{
		"testdata/violations.yaml: defaults/api/-shutdown-timeout: ",
		"testdata/violations.yaml: defaults/api/LD_PRELOAD: ",
		"testdata/violations.yaml: prod/api/http_proxy: ",
		"testdata/violations.yaml: staging/api/debug: ",
	}
	assertLinePrefixes(t, stdout, want)
}

func TestLintEnvironment(t *testing.T) {
	code, stdout, _ := runCmd(t, "lint", "--environment", "prod", "testdata/violations.yaml")
	if code != exitViolations {
		t.Errorf("exit code = %d, want %d", code, exitViolations)
	}
	assertLinePrefixes(t, stdout, []string{
		"testdata/violations.yaml: defaults/api/-shutdown-timeout: ",
		"testdata/violations.yaml: defaults/api/LD_PRELOAD: ",
		"testdata/violations.yaml: prod/api/http_proxy: ",
	})
}

func TestLintEnvironmentWithoutOverrides(t *testing.T) {
	code, stdout, _ := runCmd(t, "lint", "--environment", "dev", "testdata/clean.yaml")
	if code != exitOK || stdout != "" {
		t.Fatalf("exit %d, stdout %q; want 0, an environment without overrides uses the defaults", code, stdout)
	}
}

func TestLintSchema(t *testing.T) {
	code, stdout, _ := runCmd(t, "lint", "--schema", "testdata/schema.json", "--container", "api", "testdata/clean.yaml")
	if code != exitViolations {
		t.Errorf("exit code = %d, want %d", code, exitViolations)
	}
	assertLinePrefixes(t, stdout, []string{"testdata/clean.yaml: defaults/api/FEATURE_X: env is not in the image's flag schema"})
}

func TestLintParseError(t *testing.T) {
	code, stdout, _ := runCmd(t, "lint", "testdata/broken.yaml")
	if code != exitViolations || !strings.Contains(stdout, "testdata/broken.yaml: ") || !strings.Contains(stdout, "regions") {
		t.Fatalf("exit %d, stdout %q; want 1 and the parse error", code, stdout)
	}
}

func TestLintUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no file":                    {"lint"},
		"two files":                  {"lint", "a.yaml", "b.yaml"},
		"missing file":               {"lint", "testdata/missing.yaml"},
		"schema without --container": {"lint", "--schema", "testdata/schema.json", "testdata/clean.yaml"},
		"container without --schema": {"lint", "--container", "api", "testdata/clean.yaml"},
		"unknown container":          {"lint", "--schema", "testdata/schema.json", "--container", "web", "testdata/clean.yaml"},
		"missing schema":             {"lint", "--schema", "testdata/missing.json", "--container", "api", "testdata/clean.yaml"},
		"unknown flag":               {"lint", "--bogus", "testdata/clean.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runCmd(t, args...)
			if code != exitUsage || stdout != "" || stderr == "" {
				t.Fatalf("exit %d, stdout %q, stderr %q; want 2 with a message on stderr", code, stdout, stderr)
			}
		})
	}
}

func TestLintExamples(t *testing.T) {
	files, err := filepath.Glob("../../examples/*/app-config.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no example app-config.yaml files found (err %v)", err)
	}
	for _, f := range files {
		if code, stdout, stderr := runCmd(t, "lint", f); code != exitOK {
			t.Errorf("lint %s: exit %d\n%s%s", f, code, stdout, stderr)
		}
	}
}

// assertLinePrefixes checks that output has exactly len(want) lines and that
// line i starts with want[i].
func assertLinePrefixes(t *testing.T, output string, want []string) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), len(want), output)
	}
	for i, prefix := range want {
		if !strings.HasPrefix(lines[i], prefix) {
			t.Errorf("line %d = %q, want prefix %q", i+1, lines[i], prefix)
		}
	}
}

func TestLintHelp(t *testing.T) {
	code, _, stderr := runCmd(t, "lint", "-h")
	if code != exitOK || !strings.Contains(stderr, "usage: configupdater lint") {
		t.Fatalf("exit %d, stderr %q; want 0 and the usage text", code, stderr)
	}
}

func TestLintOversizeIsAProblem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.yaml")
	if err := os.WriteFile(path, []byte(strings.Repeat("#", 65<<10)), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd(t, "lint", path)
	if code != exitViolations || !strings.Contains(stdout, "64 KiB") {
		t.Fatalf("exit %d, stdout %q; want 1 and the size limit", code, stdout)
	}
}

func TestLintEnvironmentWithoutOverridesWarns(t *testing.T) {
	code, _, stderr := runCmd(t, "lint", "--environment", "prdo", "testdata/clean.yaml")
	if code != exitOK || !strings.Contains(stderr, `no overrides for "prdo"`) {
		t.Fatalf("exit %d, stderr %q; want 0 and a note", code, stderr)
	}
}

func TestLintParseErrorOneLinePerProblem(t *testing.T) {
	code, stdout, _ := runCmd(t, "lint", "testdata/typos.yaml")
	if code != exitViolations {
		t.Errorf("exit code = %d, want %d", code, exitViolations)
	}
	assertLinePrefixes(t, stdout, []string{"testdata/typos.yaml: line ", "testdata/typos.yaml: line "})
}
