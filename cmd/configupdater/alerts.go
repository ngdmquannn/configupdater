package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/alertrules"
	"github.com/ngdmquannn/configupdater/internal/component"
	"github.com/ngdmquannn/configupdater/internal/manifest"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

const renderAlertsUsage = `usage: configupdater render-alerts --config FILE --gitops DIR [--source REF] [--digest SHA] [--rule-file OUT] FILE

Renders FILE, a Prometheus rule file, into <spec.alerts.path>/app-alerts/
inside the GitOps checkout --gitops: one PrometheusRule for the environment
of the ConfigUpdater in --config. Every expression is limited to
spec.alerts.namespace and rules that skip the environment are left out.
Nothing is written if any check fails. --rule-file also writes the same
groups as a plain rule file, for promtool check rules. render-alerts never
reads spec.targets, and render never reads spec.alerts.
Exit status: 0 written or unchanged, 1 problems found, 2 usage or I/O error.
`

func renderAlertsCommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("render-alerts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, renderAlertsUsage) }
	configPath := fs.String("config", "", "ConfigUpdater file")
	gitops := fs.String("gitops", "", "GitOps checkout to write into")
	source := fs.String("source", localSource, "artifact reference recorded in the header")
	digest := fs.String("digest", "", "artifact digest recorded in the header")
	ruleFile := fs.String("rule-file", "", "also write the rendered groups to this file, for promtool")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	fail := func(format string, args ...any) int { return usageErrorFor(stderr, "render-alerts", format, args...) }
	if *configPath == "" || *gitops == "" || fs.NArg() != 1 {
		return fail("render-alerts needs --config, --gitops and one rule file")
	}
	file := fs.Arg(0)

	cuData, err := readLimited(*configPath)
	if err != nil {
		return fail("%v", err)
	}
	cu, err := v1alpha1.Load(cuData)
	if err != nil {
		return fail("%s: %v", *configPath, err)
	}
	a := cu.Spec.Alerts
	if a == nil {
		return fail("%s: spec.alerts is not set", *configPath)
	}
	env := cu.Spec.Environment
	h := component.Header{Source: *source, Digest: *digest, ConfigUpdater: cu.Metadata.Namespace + "/" + cu.Metadata.Name, Environment: env}
	if _, err := h.Comment(); err != nil {
		return fail("%v", err)
	}
	dir, create, err := alertsDir(*gitops, a.Path)
	if err != nil {
		return fail("%v", err)
	}

	data, err := readLimited(file)
	if err != nil {
		return fail("%v", err)
	}
	f, err := alertrules.Parse(data)
	if err != nil {
		printLines(stdout, file, err)
		return exitViolations
	}
	if report(stdout, map[string][]validate.Violation{file: alertrules.Check(*a, f)}, env) > 0 {
		return exitViolations
	}
	res, err := alertrules.Render(*a, env, f)
	if err != nil {
		printLines(stdout, file, err)
		return exitViolations
	}
	files, err := alertrules.Files(h, *a, res)
	if err != nil {
		printLines(stdout, file, err)
		return exitViolations
	}
	if *ruleFile != "" {
		if code := writeRuleFile(stdout, stderr, file, *ruleFile, res); code != exitOK {
			return code
		}
	}
	if create {
		// A directory in a Git checkout; Git records no directory modes.
		// nosemgrep: incorrect-default-permission -- a normal directory in a Git checkout, as #nosec below says
		if err := os.Mkdir(dir, 0o755); err != nil { // #nosec G301 -- see above
			return fail("%s: %v", a.Path, err)
		}
	}
	changed, err := component.WriteDir(filepath.Join(dir, alertrules.Dir), files)
	if err != nil {
		return fail("%s: %v", a.Path, err)
	}
	state := "unchanged"
	if changed {
		state = "written"
	}
	switch n := len(res.Skipped); n {
	case 0:
	case 1:
		state += " (1 rule skipped in " + env + ")"
	default:
		state += fmt.Sprintf(" (%d rules skipped in %s)", n, env)
	}
	fmt.Fprintf(stdout, "%s: %s\n", displayPath(a.Path+"/"+alertrules.Dir), state)
	return exitOK
}

// alertsDir returns gitops/p after checking that it is a directory inside
// the checkout that neither is nor passes through a symlink. For the first
// render of a new environment, p may be missing if its parent passes the
// same check; create is then true and the caller makes the directory once
// every check has passed.
func alertsDir(gitops, p string) (dir string, create bool, err error) {
	full := filepath.Join(gitops, filepath.FromSlash(p))
	if _, err := os.Lstat(full); errors.Is(err, fs.ErrNotExist) {
		if parent := path.Dir(p); parent != "." {
			if _, err := checkedDir(gitops, parent); err != nil {
				return "", false, err
			}
		}
		return full, true, nil
	}
	dir, err = checkedDir(gitops, p)
	return dir, false, err
}

func checkedDir(gitops, p string) (string, error) {
	dirs, err := manifest.Targets(gitops, p)
	if err != nil {
		return "", fmt.Errorf("spec.alerts.path: %w", err)
	}
	if len(dirs) != 1 || dirs[0] != p {
		return "", fmt.Errorf("spec.alerts.path %q must name one directory", p)
	}
	return filepath.Join(gitops, filepath.FromSlash(p)), nil
}

// writeRuleFile writes the plain rule file for promtool. It holds no
// secrets, and promtool may run as another user in a container, so it is
// world-readable.
func writeRuleFile(stdout, stderr io.Writer, file, out string, res alertrules.Result) int {
	data, err := alertrules.RuleFile(res)
	if err != nil {
		printLines(stdout, file, err)
		return exitViolations
	}
	if err := os.WriteFile(out, data, 0o644); err != nil { // #nosec G306 -- see above
		return usageErrorFor(stderr, "render-alerts", "%v", err)
	}
	return exitOK
}
