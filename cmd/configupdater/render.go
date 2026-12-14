package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/appconfig"
	"github.com/ngdmquannn/configupdater/internal/component"
	"github.com/ngdmquannn/configupdater/internal/manifest"
	"github.com/ngdmquannn/configupdater/internal/policy"
	"github.com/ngdmquannn/configupdater/internal/render"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

const renderUsage = `usage: configupdater render --config FILE --gitops DIR [--source REF --digest SHA] [--check] FILE

Renders FILE, an app-config.yaml, into <target>/app-config/ for every target
of the ConfigUpdater in --config, inside the GitOps checkout --gitops. Nothing
is written if any check fails. With --check, nothing is written either; out
of date directories are listed and count as problems. --check without
--source and --digest compares against the header already in the first
target directory that has a usable one; give both flags or neither.
Exit status: 0 written or unchanged, 1 problems found, 2 usage or I/O error.
`

// localSource is the source render records without --source.
const localSource = "local"

// maxTargets bounds how many directories one render builds.
const maxTargets = 100

// renderJob is the Component to write into one target directory.
type renderJob struct {
	dir     string
	patches []component.Patch
}

func renderCommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, renderUsage) }
	configPath := fs.String("config", "", "ConfigUpdater file")
	gitops := fs.String("gitops", "", "GitOps checkout to write into")
	source := fs.String("source", localSource, "artifact reference recorded in the header")
	digest := fs.String("digest", "", "artifact digest recorded in the header")
	check := fs.Bool("check", false, "report out of date directories instead of writing")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *configPath == "" || *gitops == "" || fs.NArg() != 1 {
		return usageErrorFor(stderr, "render", "render needs --config, --gitops and one app-config.yaml")
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if *check && set["source"] != set["digest"] {
		return usageErrorFor(stderr, "render", "--check needs both --source and --digest, or neither to compare against the header")
	}
	file := fs.Arg(0)

	cuData, err := readLimited(*configPath)
	if err != nil {
		return usageErrorFor(stderr, "render", "%v", err)
	}
	cu, err := v1alpha1.Load(cuData)
	if err != nil {
		return usageErrorFor(stderr, "render", "%s: %v", *configPath, err)
	}
	data, err := readLimited(file)
	if err != nil {
		return usageErrorFor(stderr, "render", "%v", err)
	}
	cfg, err := appconfig.Parse(data)
	if err != nil {
		printLines(stdout, file, err)
		return exitViolations
	}

	env := cu.Spec.Environment
	h := component.Header{Source: *source, Digest: *digest, ConfigUpdater: cu.Metadata.Namespace + "/" + cu.Metadata.Name, Environment: env}
	checkout, err := manifest.Open(*gitops)
	if err != nil {
		return usageErrorFor(stderr, "render", "%v", err)
	}
	problems := map[string][]validate.Violation{file: append(validate.AppConfig(cfg, env), unselected(cu, cfg)...)}
	jobs, err := planJobs(cu, cfg.Merge(env), *gitops, checkout, problems)
	if err != nil {
		return usageErrorFor(stderr, "render", "%v", err)
	}
	if !hasProblems(problems) {
		verifyJobs(checkout, h, jobs, problems)
	}
	if n := report(stdout, problems, env); n > 0 {
		return exitViolations
	}

	if *check {
		var reasons map[string]string
		if !set["source"] {
			h, reasons = headerFromTargets(*gitops, h, cu.Spec.Source.Repository, jobs)
		}
		return checkJobs(stdout, stderr, *gitops, h, reasons, jobs)
	}
	for _, j := range jobs {
		changed, err := component.Write(filepath.Join(*gitops, j.dir), h, j.patches)
		if err != nil {
			return usageErrorFor(stderr, "render", "%s: %v", j.dir, err)
		}
		state := "unchanged"
		if changed {
			state = "written"
		}
		fmt.Fprintf(stdout, "%s/%s: %s\n", j.dir, manifest.ComponentDir, state)
	}
	return exitOK
}

// checkJobs lists every target whose app-config differs from what render
// would write, without writing. A directory in reasons is out of date
// without comparing, and its line names the reason.
func checkJobs(stdout, stderr io.Writer, gitops string, h component.Header, reasons map[string]string, jobs []renderJob) int {
	code := exitOK
	for _, j := range jobs {
		if reason, ok := reasons[j.dir]; ok {
			fmt.Fprintf(stdout, "%s/%s: out of date (%s)\n", j.dir, manifest.ComponentDir, reason)
			code = exitViolations
			continue
		}
		ok, err := component.UpToDate(filepath.Join(gitops, j.dir), h, j.patches)
		if err != nil {
			return usageErrorFor(stderr, "render", "%s: %v", j.dir, err)
		}
		if !ok {
			fmt.Fprintf(stdout, "%s/%s: out of date\n", j.dir, manifest.ComponentDir)
			code = exitViolations
		}
	}
	return code
}

// unselected reports AppConfig entries that no workload in the ConfigUpdater
// selects. Render would never apply them, and the pod would stay healthy
// without them. Keys that exist only in overrides are left to the
// unknown-workload rule.
func unselected(cu *v1alpha1.ConfigUpdater, cfg *appconfig.AppConfig) []validate.Violation {
	selected := map[string]bool{}
	for _, t := range cu.Spec.Targets {
		for _, w := range t.Workloads {
			selected[w.Container] = true
		}
	}
	var out []validate.Violation
	for _, name := range slices.Sorted(maps.Keys(cfg.Workloads)) {
		if !selected[name] {
			// The entry lives in workloads, which lint labels "defaults".
			out = append(out, validate.Violation{Environment: "defaults", Workload: name, Rule: validate.RuleUnselected,
				Message: "no workload in the ConfigUpdater selects this container"})
		}
	}
	return out
}

// planJobs builds every target directory and works out its patches. Problems
// are added to problems, keyed by the file or directory they belong to.
func planJobs(cu *v1alpha1.ConfigUpdater, merged map[string]appconfig.WorkloadConfig, gitops string,
	checkout *manifest.Checkout, problems map[string][]validate.Violation) ([]renderJob, error) {
	total := 0
	byDir := map[string][]component.Patch{}
	// Overlapping targets or selectors can pick the same container twice.
	// An identical patch is kept once; a different one is a problem.
	patchFor := map[string]map[string]component.Patch{}
	for _, t := range cu.Spec.Targets {
		dirs, err := manifest.Targets(gitops, t.Path)
		if err != nil {
			return nil, err
		}
		if total += len(dirs); total > maxTargets {
			return nil, fmt.Errorf("the targets match more than %d directories; the limit is %d", total-1, maxTargets)
		}
		for _, dir := range dirs {
			rm, err := checkout.Build(dir)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", dir, err)
			}
			// Every matched directory gets a Component, even an empty one, so
			// a container removed from the AppConfig loses its old patch.
			if _, ok := byDir[dir]; !ok {
				byDir[dir] = []component.Patch{}
				patchFor[dir] = map[string]component.Patch{}
			}
			for _, w := range t.Workloads {
				wc, ok := merged[w.Container]
				if !ok {
					continue // the AppConfig sets nothing for this container
				}
				containers, err := manifest.Workloads(rm, w)
				if err != nil {
					problems[dir] = append(problems[dir], validate.Violation{Workload: w.Container, Rule: validate.RuleRender, Message: err.Error()})
					continue
				}
				envMode := w.Render.As == v1alpha1.RenderEnv
				out, vs := render.Workload(w.Render, w.Container, wc)
				problems[dir] = append(problems[dir], policy.Check(cu.Spec.Policy, w.Container, wc, envMode)...)
				problems[dir] = append(problems[dir], vs...)
				var argNames []string
				if !envMode {
					argNames = append(slices.Collect(maps.Keys(wc.Flags)), wc.Passthrough...)
				}
				for _, c := range containers {
					p := component.Patch{Workload: c, Container: w.Container, Out: out}
					switch prev, seen := patchFor[dir][p.FileName()]; {
					case !seen:
						patchFor[dir][p.FileName()] = p
						problems[dir] = append(problems[dir], manifest.Conflicts(c, w.Render.ArgTemplate, argNames, out)...)
						byDir[dir] = append(byDir[dir], p)
					case !reflect.DeepEqual(prev, p):
						problems[dir] = append(problems[dir], validate.Violation{Workload: c.Name, Key: w.Container, Rule: validate.RuleDuplicate,
							Message: "workload and container selected more than once with different render settings, or two workloads share a name"})
					}
				}
			}
		}
	}
	var jobs []renderJob
	for _, dir := range slices.Sorted(maps.Keys(byDir)) {
		jobs = append(jobs, renderJob{dir, byDir[dir]})
	}
	return jobs, nil
}
