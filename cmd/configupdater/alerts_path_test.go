package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The first render for a new environment creates <spec.alerts.path> when
// its parent exists.
func TestRenderAlertsCreatesPath(t *testing.T) {
	gitops := t.TempDir()
	if code, stdout, stderr := renderAlerts(t, alertsConfig, gitops, alertsRules); code != exitOK || !strings.HasPrefix(stdout, "dev/app-alerts: written") {
		t.Fatalf("exit %d\n%s%s", code, stdout, stderr)
	}
	nested := editedCopy(t, alertsConfig, "configupdater.yaml", "    path: dev\n", "    path: envs/dev\n")
	if err := os.Mkdir(filepath.Join(gitops, "envs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := renderAlerts(t, nested, gitops, alertsRules); code != exitOK {
		t.Fatalf("nested: exit %d\n%s%s", code, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(gitops, "envs", "dev", "app-alerts", "prometheusrule.yaml")); err != nil {
		t.Error(err)
	}
}

func TestRenderAlertsCreatesNothingOnProblems(t *testing.T) {
	gitops := t.TempDir()
	rules := editedCopy(t, alertsRules, "api.yaml", "severity: critical", "severity: info")
	if code, _, _ := renderAlerts(t, alertsConfig, gitops, rules); code != exitViolations {
		t.Fatalf("exit %d, want %d", code, exitViolations)
	}
	if _, err := os.Stat(filepath.Join(gitops, "dev")); !os.IsNotExist(err) {
		t.Errorf("dev was created despite a problem: %v", err)
	}
}

func TestRenderAlertsRefusesSymlinkedParent(t *testing.T) {
	gitops := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(gitops, "envs")); err != nil {
		t.Fatal(err)
	}
	nested := editedCopy(t, alertsConfig, "configupdater.yaml", "    path: dev\n", "    path: envs/dev\n")
	if code, _, stderr := renderAlerts(t, nested, gitops, alertsRules); code != exitUsage || !strings.Contains(stderr, "symlink") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("render-alerts wrote through the symlink: %v", entries)
	}
}
