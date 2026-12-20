package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const (
	alertsConfig = "../../examples/alerts/configupdater-dev.yaml"
	alertsRules  = "../../examples/alerts/alert-rules.yaml"
	alertsGitops = "../../examples/alerts/gitops"
)

func renderAlerts(t *testing.T, cfg, gitops, rules string, extra ...string) (int, string, string) {
	t.Helper()
	args := append([]string{"render-alerts", "--config", cfg, "--gitops", gitops}, extra...)
	return runCmd(t, append(args, rules)...)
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
	written, _ := os.ReadFile(filepath.Join(gitops, "dev", "app-alerts", "prometheusrule.yaml"))
	committed, _ := os.ReadFile(filepath.Join(alertsGitops, "dev", "app-alerts", "prometheusrule.yaml"))
	if len(committed) == 0 || string(written) != string(committed) {
		t.Error("app-alerts was rewritten despite a problem")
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

func TestRenderAlertsUsageErrors(t *testing.T) {
	gitops := copyTree(t, alertsGitops)
	nested := editedCopy(t, alertsConfig, "configupdater.yaml", "    path: dev\n", "    path: envs/dev\n")
	for name, args := range map[string][]string{
		"no config":      {"render-alerts", "--gitops", gitops, alertsRules},
		"no file":        {"render-alerts", "--config", alertsConfig, "--gitops", gitops},
		"bad source":     {"render-alerts", "--config", alertsConfig, "--gitops", gitops, "--source", "a\nb", alertsRules},
		"missing parent": {"render-alerts", "--config", nested, "--gitops", t.TempDir(), alertsRules},
	} {
		if code, _, _ := runCmd(t, args...); code != exitUsage {
			t.Errorf("%s: exit %d, want %d", name, code, exitUsage)
		}
	}
}

func TestRenderAlertsRefusesSymlinkedPath(t *testing.T) {
	gitops := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(gitops, "dev")); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := renderAlerts(t, alertsConfig, gitops, alertsRules); code != exitUsage || !strings.Contains(stderr, "symlink") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}

func TestRenderAlertsRuleFile(t *testing.T) {
	gitops := copyTree(t, alertsGitops)
	out := filepath.Join(t.TempDir(), "rules-dev.yaml")
	if code, stdout, stderr := renderAlerts(t, alertsConfig, gitops, alertsRules, "--rule-file", out); code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, stdout, stderr)
	}
	ruleFile, err := os.ReadFile(out)
	if err != nil || !strings.HasPrefix(string(ruleFile), "groups:\n") {
		t.Fatalf("rule file = %v\n%s", err, ruleFile)
	}
	// promtool must check exactly what is deployed.
	deployed, _ := os.ReadFile(filepath.Join(gitops, "dev", "app-alerts", "prometheusrule.yaml"))
	var object struct {
		Spec any `yaml:"spec"`
	}
	var plain any
	if yaml.Unmarshal(deployed, &object) != nil || yaml.Unmarshal(ruleFile, &plain) != nil || !reflect.DeepEqual(object.Spec, plain) {
		t.Errorf("the rule file and the PrometheusRule differ:\n%s\n%s", ruleFile, deployed)
	}
}

func TestRenderAlertsIgnoresTargets(t *testing.T) {
	cfg := editedCopy(t, alertsConfig, "configupdater.yaml", "    - path: dev\n", "    - path: does-not-exist\n")
	if code, stdout, stderr := renderAlerts(t, cfg, copyTree(t, alertsGitops), alertsRules); code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, stdout, stderr)
	}
}

func TestRenderIgnoresAlerts(t *testing.T) {
	data, err := os.ReadFile(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	section, _ := os.ReadFile(alertsConfig)
	alerts := string(section[strings.Index(string(section), "  alerts:\n"):])
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	if err := os.WriteFile(cfg, append(data, alerts...), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCmd(t, "render", "--config", cfg, "--gitops", exampleGitops, "--check",
		"--source", "registry.example.com/game/arena-config:dev-1043-e5f6a7b8",
		"--digest", "sha256:0000000000000000000000000000000000000000000000000000000000000000", exampleAppConfig)
	if code != exitOK {
		t.Fatalf("render with spec.alerts changed app-config (exit %d):\n%s%s", code, stdout, stderr)
	}
}

func TestRenderAlertsNoRules(t *testing.T) {
	rules := filepath.Join(t.TempDir(), "api.yaml")
	if err := os.WriteFile(rules, []byte("groups: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := renderAlerts(t, alertsConfig, copyTree(t, alertsGitops), rules)
	if code != exitViolations || !strings.Contains(stdout, "api.yaml: file has no rules") {
		t.Fatalf("exit %d, stdout %q", code, stdout)
	}
}
