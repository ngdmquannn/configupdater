package main

import (
	"bytes"
	"strings"
	"testing"
)

// runCmd runs the CLI with args and returns its exit code and output.
func runCmd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRunNoArgsPrintsUsage(t *testing.T) {
	code, stdout, stderr := runCmd(t)
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "usage: configupdater <command>") {
		t.Errorf("stderr = %q, want usage line", stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want usage on stderr only", stdout)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	code, _, stderr := runCmd(t, "bogus")
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, `unknown command "bogus"`) {
		t.Errorf("stderr = %q, want unknown command", stderr)
	}
}

func TestUsageListsVersion(t *testing.T) {
	_, _, stderr := runCmd(t)
	if !strings.Contains(stderr, "commands: lint, render, render-alerts, version\n") {
		t.Errorf("stderr = %q, want the command list", stderr)
	}
	if strings.Contains(stderr, "-version") || strings.Contains(stderr, "help") {
		t.Errorf("stderr = %q, want no aliases listed", stderr)
	}
}

func TestRunHelp(t *testing.T) {
	for _, name := range []string{"help", "-h", "--help"} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runCmd(t, name)
			if code != exitOK || stdout != "" {
				t.Fatalf("exit %d, stdout %q; want 0 and no stdout", code, stdout)
			}
			if !strings.HasPrefix(stderr, "usage: configupdater <command>") {
				t.Errorf("stderr = %q, want top-level usage", stderr)
			}
		})
	}
}
