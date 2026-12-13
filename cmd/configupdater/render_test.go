package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	exampleConfig    = "../../examples/sharded-server/configupdater.yaml"
	exampleAppConfig = "../../examples/sharded-server/app-config.yaml"
	exampleGitops    = "../../examples/sharded-server/gitops"
)

// copyTree copies a directory of regular files for a test to change.
func copyTree(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(dst, filepath.Dir(rel)), 0o750); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestRenderExample(t *testing.T) {
	gitops := copyTree(t, exampleGitops)
	code, stdout, stderr := runCmd(t, "render", "--config", exampleConfig, "--gitops", gitops, exampleAppConfig)
	if code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, stdout, stderr)
	}
	patch, err := os.ReadFile(filepath.Join(gitops, "shard-1", "app-config", "shard-1.server.patch.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patch), "value: ARENA_SHARD_ID=$(ARENA_SHARD_ID)") {
		t.Errorf("patch lacks the passthrough entry:\n%s", patch)
	}
	if !strings.Contains(stdout, "shard-1/app-config") {
		t.Errorf("stdout %q should name the written directory", stdout)
	}
}

func TestRenderStopsOnProblems(t *testing.T) {
	gitops := copyTree(t, exampleGitops)
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	data, err := os.ReadFile(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	strict := strings.Replace(string(data), `denyFlags: ["ARENA_SHARD_ID",`, `denyFlags: ["ARENA_LOADTEST", "ARENA_SHARD_ID",`, 1)
	if err := os.WriteFile(cfg, []byte(strict), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd(t, "render", "--config", cfg, "--gitops", gitops, exampleAppConfig)
	if code != exitViolations || !strings.Contains(stdout, "dev/server/ARENA_LOADTEST: denied by the ConfigUpdater policy") {
		t.Fatalf("exit %d, stdout %q; want the policy problem", code, stdout)
	}
	if _, err := os.Stat(filepath.Join(gitops, "shard-1", "app-config", "server.patch.yaml")); err != nil {
		t.Errorf("render changed the checkout despite a problem: %v", err)
	}
}

func TestRenderReportsBaseConflicts(t *testing.T) {
	gitops := copyTree(t, exampleGitops)
	dep := filepath.Join(gitops, "shard-1", "deployment.yaml")
	data, err := os.ReadFile(dep)
	if err != nil {
		t.Fatal(err)
	}
	withVar := strings.Replace(string(data), "- $(SERVER_KEY)", "- $(SERVER_KEY)\n            - --var\n            - ARENA_ENV=prod", 1)
	if err := os.WriteFile(dep, []byte(withVar), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd(t, "render", "--config", exampleConfig, "--gitops", gitops, exampleAppConfig)
	if code != exitViolations || !strings.Contains(stdout, "shard-1: dev/shard-1/ARENA_ENV: flag is already set in the base arguments") {
		t.Fatalf("exit %d, stdout %q; want the duplicate", code, stdout)
	}
}

func TestRenderUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no config":   {"render", "--gitops", exampleGitops, exampleAppConfig},
		"no gitops":   {"render", "--config", exampleConfig, exampleAppConfig},
		"no file":     {"render", "--config", exampleConfig, "--gitops", exampleGitops},
		"bad config":  {"render", "--config", exampleAppConfig, "--gitops", exampleGitops, exampleAppConfig},
		"missing dir": {"render", "--config", exampleConfig, "--gitops", "testdata/none", exampleAppConfig},
	} {
		t.Run(name, func(t *testing.T) {
			if code, _, stderr := runCmd(t, args...); code != exitUsage || stderr == "" {
				t.Fatalf("exit %d, stderr %q; want 2", code, stderr)
			}
		})
	}
}
