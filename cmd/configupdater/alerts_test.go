package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	alertsConfig = "testdata/alerts/configupdater.yaml"
	alertsRules  = "testdata/alerts/api.yaml"
	alertsGitops = "testdata/alerts/gitops"
)

func renderAlerts(t *testing.T, cfg, gitops, rules string) (int, string, string) {
	t.Helper()
	return runCmd(t, "render-alerts", "--config", cfg, "--gitops", gitops, rules)
}

// editedCopy writes data with old replaced to dir/name and returns its path.
func editedCopy(t *testing.T, src, name, old, replacement string) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), old, replacement, 1)
	if edited == string(data) {
		t.Fatalf("%q not found in %s", old, src)
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRenderAlertsWrites(t *testing.T) {
	gitops := copyTree(t, alertsGitops)
	code, stdout, stderr := renderAlerts(t, alertsConfig, gitops, alertsRules)
	if code != exitOK || stdout != "dev/app-alerts: written (1 rule skipped in dev)\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	rule, err := os.ReadFile(filepath.Join(gitops, "dev", "app-alerts", "prometheusrule.yaml"))
	if err != nil || !strings.Contains(string(rule), "# configupdater: configupdater-system/api-dev (environment: dev)\n# skipped in dev: ApiSlowerThanBaseline\n") {
		t.Fatalf("prometheusrule.yaml = %v\n%s", err, rule)
	}
}

func TestRenderAlertsUnchanged(t *testing.T) {
	gitops := copyTree(t, alertsGitops)
	renderAlerts(t, alertsConfig, gitops, alertsRules)
	code, stdout, _ := renderAlerts(t, alertsConfig, gitops, alertsRules)
	if code != exitOK || stdout != "dev/app-alerts: unchanged (1 rule skipped in dev)\n" {
		t.Fatalf("exit %d, stdout %q", code, stdout)
	}
}

func TestRenderAlertsPolicyProblem(t *testing.T) {
	gitops := copyTree(t, alertsGitops)
	rules := editedCopy(t, alertsRules, "api.yaml", "severity: critical", "severity: critical\n          cluster: b")
	code, stdout, _ := renderAlerts(t, alertsConfig, gitops, rules)
	if code != exitViolations || !strings.Contains(stdout, "api.yaml: dev/api-alerts/ApiErrorRateHigh: label cluster is set by the platform\n") {
		t.Fatalf("exit %d, stdout %q", code, stdout)
	}
	if _, err := os.Stat(filepath.Join(gitops, "dev", "app-alerts")); !os.IsNotExist(err) {
		t.Errorf("app-alerts was written despite a problem: %v", err)
	}
}

func TestRenderAlertsParseError(t *testing.T) {
	rules := editedCopy(t, alertsRules, "api.yaml", "for: 5m", "for: 5m\n        foo: 1")
	code, stdout, _ := renderAlerts(t, alertsConfig, copyTree(t, alertsGitops), rules)
	if code != exitViolations || !strings.Contains(stdout, "api.yaml: line 15: unknown field foo") {
		t.Fatalf("exit %d, stdout %q", code, stdout)
	}
}

func TestRenderAlertsNoAlertsSection(t *testing.T) {
	data, err := os.ReadFile(alertsConfig)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	if err := os.WriteFile(cfg, data[:strings.Index(string(data), "  alerts:\n")], 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := renderAlerts(t, cfg, copyTree(t, alertsGitops), alertsRules)
	if code != exitUsage || !strings.Contains(stderr, "spec.alerts is not set") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}
