package main

import (
	"testing"
)

// TestExamplesAlertsUpToDate renders examples/alerts for each environment
// with the header values its committed tree records and expects nothing
// to change.
func TestExamplesAlertsUpToDate(t *testing.T) {
	gitops := copyTree(t, "../../examples/alerts/gitops")
	for _, env := range []string{"dev", "prod"} {
		code, stdout, stderr := runCmd(t, "render-alerts",
			"--config", "../../examples/alerts/configupdater-"+env+".yaml", "--gitops", gitops,
			"--source", "registry.example.com/api/alert-rules:"+env+"-12-abcdef12",
			"--digest", "sha256:0000000000000000000000000000000000000000000000000000000000000000",
			"../../examples/alerts/alert-rules.yaml")
		want := env + "/app-alerts: unchanged"
		if env == "dev" {
			want += " (1 rule skipped in dev)"
		}
		if code != exitOK || stdout != want+"\n" {
			t.Errorf("examples/alerts/gitops/%s is out of date; regenerate it with render-alerts (exit %d):\n%s%s", env, code, stdout, stderr)
		}
	}
}
