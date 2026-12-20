package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	jobsConfig    = "testdata/jobs/configupdater.yaml"
	jobsAppConfig = "testdata/jobs/app-config.yaml"
	jobsGitops    = "testdata/jobs/gitops"
	jobsSource    = "registry.example.com/batch/batch-config:dev-7-0a1b2c3d"
)

// copyJobs copies the Job and CronJob fixture without its committed
// Component, for a test to render into.
func copyJobs(t *testing.T) string {
	t.Helper()
	gitops := copyTree(t, jobsGitops)
	if err := os.RemoveAll(filepath.Join(gitops, "dev", "app-config")); err != nil {
		t.Fatal(err)
	}
	return gitops
}

func renderJobs(t *testing.T, cfg, gitops string, extra ...string) (int, string) {
	t.Helper()
	args := append([]string{"render", "--config", cfg, "--gitops", gitops}, extra...)
	code, stdout, stderr := runCmd(t, append(args, jobsAppConfig)...)
	return code, stdout + stderr
}

func TestRenderJobsGolden(t *testing.T) {
	// render's verify step builds dev again with the Component and checks
	// each container, so exit 0 also proves the CronJob path applies.
	gitops := copyJobs(t)
	if code, out := renderJobs(t, jobsConfig, gitops, "--source", jobsSource, "--digest", exampleDigest); code != exitOK {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, name := range []string{"kustomization.yaml", "migrate.app.patch.yaml", "nightly.app.patch.yaml"} {
		got, err := os.ReadFile(filepath.Join(gitops, "dev", "app-config", name))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(jobsGitops, "dev", "app-config", name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from the committed fixture:\n%s", name, got)
		}
	}
}

func TestRenderCheckJobsGolden(t *testing.T) {
	if code, out := renderJobs(t, jobsConfig, jobsGitops, "--check"); code != exitOK {
		t.Fatalf("%s is out of date; regenerate it with render (exit %d):\n%s", jobsGitops, code, out)
	}
}

func TestRenderJobSharingDeploymentName(t *testing.T) {
	gitops := copyJobs(t)
	deployment := "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: migrate}\nspec:\n  selector: {matchLabels: {app: migrate}}\n" +
		"  template:\n    metadata: {labels: {app: migrate}}\n    spec:\n      containers: [{name: app, image: registry.example.com/batch/app:dev}]\n"
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(gitops, "dev", name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("deployment.yaml", deployment)
	write("kustomization.yaml", "resources: [job.yaml, cronjob.yaml, deployment.yaml]\ncomponents: [app-config]\n")
	data, err := os.ReadFile(jobsConfig)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	both := strings.Replace(string(data), "        - {kind: Job,", "        - {kind: Deployment, name: migrate, container: app}\n        - {kind: Job,", 1)
	if err := os.WriteFile(cfg, []byte(both), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := renderJobs(t, cfg, gitops)
	if code != exitViolations || !strings.Contains(out, "two workloads share a name") {
		t.Fatalf("exit %d, output %q; want the shared name reported", code, out)
	}
	if _, err := os.Stat(filepath.Join(gitops, "dev", "app-config")); !os.IsNotExist(err) {
		t.Errorf("render wrote app-config despite the problem: %v", err)
	}
}
