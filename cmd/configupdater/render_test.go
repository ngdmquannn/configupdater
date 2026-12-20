package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	exampleConfig    = "../../examples/sharded-server/configupdater.yaml"
	exampleAppConfig = "../../examples/sharded-server/app-config.yaml"
	exampleGitops    = "../../examples/sharded-server/gitops"
)

// copyExample copies the example GitOps checkout for a test to change.
func copyExample(t *testing.T) string {
	t.Helper()
	return copyTree(t, exampleGitops)
}

// copyTree copies the files under src into a new temporary directory.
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
	gitops := copyExample(t)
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
	gitops := copyExample(t)
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	data, err := os.ReadFile(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	strict := strings.Replace(string(data), `denyFlags: ["ARENA_SHARD_ID",`, `denyFlags: ["ARENA_LOADTEST", "ARENA_SHARD_ID",`, 1)
	if err := os.WriteFile(cfg, []byte(strict), 0o600); err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(gitops, "shard-1", "app-config", "shard-1.server.patch.yaml")
	before, _ := os.ReadFile(patch)
	if err := os.WriteFile(patch, append(before, '#'), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd(t, "render", "--config", cfg, "--gitops", gitops, exampleAppConfig)
	if code != exitViolations || !strings.Contains(stdout, "dev/server/ARENA_LOADTEST: denied by the ConfigUpdater policy") {
		t.Fatalf("exit %d, stdout %q; want the policy problem", code, stdout)
	}
	if after, _ := os.ReadFile(patch); string(after) != string(before)+"#" {
		t.Error("render changed the checkout despite a problem")
	}
}

func TestRenderReportsBaseConflicts(t *testing.T) {
	gitops := copyExample(t)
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
	if code != exitViolations || !strings.Contains(stdout, "shard-1: dev/shard-1/ARENA_ENV: flag is already set in the base command or arguments") {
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

// exampleRender renders the sharded-server example with the header values
// its committed fixture records.
func exampleRender(t *testing.T, gitops string, extra ...string) (int, string) {
	t.Helper()
	args := append([]string{"render", "--config", exampleConfig, "--gitops", gitops,
		"--source", "registry.example.com/game/arena-config:dev-1043-e5f6a7b8",
		"--digest", "sha256:0000000000000000000000000000000000000000000000000000000000000000"}, extra...)
	code, stdout, stderr := runCmd(t, append(args, exampleAppConfig)...)
	return code, stdout + stderr
}

func TestRenderCheckMatchesCommittedExample(t *testing.T) {
	if code, out := exampleRender(t, exampleGitops, "--check"); code != exitOK {
		t.Fatalf("examples/sharded-server/gitops is out of date; regenerate it with render (exit %d):\n%s", code, out)
	}
}

func TestRenderCheckReportsDrift(t *testing.T) {
	gitops := copyExample(t)
	patch := filepath.Join(gitops, "shard-1", "app-config", "shard-1.server.patch.yaml")
	data, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(patch, []byte(strings.Replace(string(data), "ARENA_ENV=dev", "ARENA_ENV=prod", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := exampleRender(t, gitops, "--check")
	if code != exitViolations || !strings.Contains(out, "shard-1/app-config: out of date") {
		t.Fatalf("exit %d, output %q; want the drift reported", code, out)
	}
	after, _ := os.ReadFile(patch)
	if !strings.Contains(string(after), "ARENA_ENV=prod") {
		t.Error("--check must not write")
	}
}

func TestRenderClearsAContainerNoLongerConfigured(t *testing.T) {
	// The ConfigUpdater selects server and worker; the AppConfig now only
	// configures worker, so server's old patch must go.
	gitops := copyExample(t)
	dep := filepath.Join(gitops, "shard-1", "deployment.yaml")
	data, err := os.ReadFile(dep)
	if err != nil {
		t.Fatal(err)
	}
	withWorker := strings.Replace(string(data), "            - $(SERVER_KEY)\n", "            - $(SERVER_KEY)\n        - name: worker\n          image: registry.example.com/game/arena-worker:dev\n", 1)
	if err := os.WriteFile(dep, []byte(withWorker), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	both := strings.Replace(string(data), "          schemaCheck: Warn\n", "          schemaCheck: Warn\n        - {kind: Deployment, nameSelector: \"shard-*\", container: worker, render: {argTemplate: [\"--var\", \"{name}={value}\"]}}\n", 1)
	if err := os.WriteFile(cfg, []byte(both), 0o600); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(t.TempDir(), "app-config.yaml")
	if err := os.WriteFile(app, []byte("apiVersion: configupdater.ngdmquannn.github.io/v1alpha1\nkind: AppConfig\nworkloads:\n  worker: {flags: {ARENA_QUEUE_DEPTH: \"8\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCmd(t, "render", "--config", cfg, "--gitops", gitops, app)
	if code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, stdout, stderr)
	}
	dir := filepath.Join(gitops, "shard-1", "app-config")
	if _, err := os.Stat(filepath.Join(dir, "shard-1.server.patch.yaml")); !os.IsNotExist(err) {
		t.Errorf("the old patch should be gone: %v", err)
	}
	k, err := os.ReadFile(filepath.Join(dir, "kustomization.yaml"))
	if err != nil || strings.Contains(string(k), "shard-1.server.patch.yaml") || !strings.Contains(string(k), "shard-1.worker.patch.yaml") {
		t.Errorf("kustomization.yaml should list only the worker patch: %q %v", k, err)
	}
}

func TestRenderMergesOverlappingTargets(t *testing.T) {
	gitops := copyExample(t)
	data, err := os.ReadFile(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	overlap := strings.Replace(string(data), "  targets:\n", "  targets:\n    - path: shard-1\n      workloads:\n        - {kind: Deployment, name: shard-1, container: server, render: {argTemplate: [\"--var\", \"{name}={value}\"]}}\n", 1)
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	if err := os.WriteFile(cfg, []byte(overlap), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := runCmd(t, "render", "--config", cfg, "--gitops", gitops, exampleAppConfig); code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, stdout, stderr)
	}
	k, _ := os.ReadFile(filepath.Join(gitops, "shard-1", "app-config", "kustomization.yaml"))
	patch, _ := os.ReadFile(filepath.Join(gitops, "shard-1", "app-config", "shard-1.server.patch.yaml"))
	if n := strings.Count(string(k), "- path:"); n != 1 {
		t.Errorf("kustomization.yaml lists %d patches, want 1:\n%s", n, k)
	}
	if n := strings.Count(string(patch), "ARENA_ENV=dev"); n != 1 {
		t.Errorf("ARENA_ENV appears %d times, want 1", n)
	}
}

func TestRenderRejectsDifferentRendersForOneWorkload(t *testing.T) {
	gitops := copyExample(t)
	data, err := os.ReadFile(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	clash := strings.Replace(string(data), "  targets:\n", "  targets:\n    - path: shard-1\n      workloads:\n        - {kind: Deployment, name: shard-1, container: server}\n", 1)
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	if err := os.WriteFile(cfg, []byte(clash), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd(t, "render", "--config", cfg, "--gitops", gitops, exampleAppConfig)
	if code != exitViolations || !strings.Contains(stdout, "selected more than once with different render settings") {
		t.Fatalf("exit %d, stdout %q; want the clash reported", code, stdout)
	}
}

func TestRenderNoticesAComponentThatIsNotApplied(t *testing.T) {
	gitops := copyExample(t)
	k := filepath.Join(gitops, "shard-1", "kustomization.yaml")
	data, err := os.ReadFile(k)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(k, []byte(strings.Replace(string(data), "components:\n  - app-config\n", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd(t, "render", "--config", exampleConfig, "--gitops", gitops, exampleAppConfig)
	if code != exitViolations || !strings.Contains(stdout, "components: [app-config]") {
		t.Fatalf("exit %d, stdout %q; want a hint to enable the Component", code, stdout)
	}
}

func TestRenderPrintsEachProblemOnce(t *testing.T) {
	_, stdout, _ := runCmd(t, "render", "--config", exampleConfig, "--gitops", copyExample(t), "testdata/violations.yaml")
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if strings.Count(stdout, line) != 1 {
			t.Fatalf("line %q printed more than once:\n%s", line, stdout)
		}
	}
}

// withConfig writes a copy of the example ConfigUpdater with old replaced.
func withConfig(t *testing.T, old, replacement string) string {
	t.Helper()
	data, err := os.ReadFile(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(data), old, replacement, 1)
	if changed == string(data) {
		t.Fatalf("%q not found in the example ConfigUpdater", old)
	}
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	if err := os.WriteFile(cfg, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestRenderSelectorWithoutMatchIsAProblem(t *testing.T) {
	cfg := withConfig(t, `nameSelector: "shard-*"`, `nameSelector: "nothing-*"`)
	code, stdout, _ := runCmd(t, "render", "--config", cfg, "--gitops", copyExample(t), exampleAppConfig)
	if code != exitViolations || !strings.Contains(stdout, `shard-1: dev/server: no Deployment matches "nothing-*"`) {
		t.Fatalf("exit %d, stdout %q; want the selector problem", code, stdout)
	}
}

func TestRenderLimitsTargets(t *testing.T) {
	gitops := t.TempDir()
	for i := 0; i <= maxTargets; i++ {
		if err := os.MkdirAll(filepath.Join(gitops, "shard-"+strconv.Itoa(i)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	code, _, stderr := runCmd(t, "render", "--config", exampleConfig, "--gitops", gitops, exampleAppConfig)
	if code == exitOK || !strings.Contains(stderr, "the limit is 100") {
		t.Fatalf("exit %d, stderr %q; want the target limit", code, stderr)
	}
}

// writeAppConfig writes the example app-config.yaml, changed by edit, to a
// temporary file.
func writeAppConfig(t *testing.T, edit func(string) string) string {
	t.Helper()
	data, err := os.ReadFile(exampleAppConfig)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "app-config.yaml")
	if err := os.WriteFile(file, []byte(edit(string(data))), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestRenderReportsUnselectedConfiguration(t *testing.T) {
	gitops := copyExample(t)
	file := writeAppConfig(t, func(s string) string {
		return strings.Replace(s, "\noverrides:", "  worker:\n    flags:\n      QUEUE_DEPTH: \"8\"\n\noverrides:", 1)
	})
	patch := filepath.Join(gitops, "shard-1", "app-config", "shard-1.server.patch.yaml")
	before, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd(t, "render", "--config", exampleConfig, "--gitops", gitops, file)
	if code != exitViolations || !strings.Contains(stdout, "app-config.yaml: defaults/worker: no workload in the ConfigUpdater selects this container") {
		t.Fatalf("exit %d, stdout %q; want the unselected entry reported", code, stdout)
	}
	if after, _ := os.ReadFile(patch); string(after) != string(before) {
		t.Error("render wrote the checkout despite an unselected entry")
	}
}

func TestRenderLeavesOverrideOnlyKeysToUnknownWorkload(t *testing.T) {
	gitops := copyExample(t)
	file := writeAppConfig(t, func(s string) string {
		return s + "  dev:\n    worker:\n      flags:\n        QUEUE_DEPTH: \"8\"\n"
	})
	code, stdout, _ := runCmd(t, "render", "--config", exampleConfig, "--gitops", gitops, file)
	if code != exitViolations || !strings.Contains(stdout, "dev/worker: override for a container that is not in workloads") {
		t.Fatalf("exit %d, stdout %q; want the unknown-workload problem", code, stdout)
	}
	if strings.Contains(stdout, "no workload in the ConfigUpdater selects") {
		t.Errorf("stdout %q reports the override-only key twice", stdout)
	}
}

func TestRenderWritesAnEmptyComponentForAnUnconfiguredTarget(t *testing.T) {
	// A second target selects worker, which the AppConfig doesn't configure:
	// its directory still gets a Component, with no patches.
	gitops := copyExample(t)
	files := map[string]string{
		"tools/kustomization.yaml":            "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [deployment.yaml]\ncomponents: [app-config]\n",
		"tools/app-config/kustomization.yaml": "apiVersion: kustomize.config.k8s.io/v1alpha1\nkind: Component\n",
		"tools/deployment.yaml": "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: tools}\nspec:\n  selector: {matchLabels: {app: tools}}\n" +
			"  template:\n    metadata: {labels: {app: tools}}\n    spec:\n      containers:\n        - {name: worker, image: registry.example.com/game/worker:dev}\n",
	}
	for name, content := range files {
		if err := os.MkdirAll(filepath.Join(gitops, filepath.Dir(name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gitops, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(exampleConfig)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "configupdater.yaml")
	two := strings.Replace(string(data), "  interval: 2m", "    - path: tools\n      workloads:\n        - {kind: Deployment, name: tools, container: worker}\n  interval: 2m", 1)
	if err := os.WriteFile(cfg, []byte(two), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCmd(t, "render", "--config", cfg, "--gitops", gitops, exampleAppConfig)
	if code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, stdout, stderr)
	}
	k, err := os.ReadFile(filepath.Join(gitops, "tools", "app-config", "kustomization.yaml"))
	if err != nil || !strings.Contains(string(k), "patches: []") {
		t.Errorf("tools/app-config/kustomization.yaml should list no patches: %q %v", k, err)
	}
	if _, err := os.Stat(filepath.Join(gitops, "shard-1", "app-config", "shard-1.server.patch.yaml")); err != nil {
		t.Errorf("shard-1 should keep its server patch: %v", err)
	}
}
