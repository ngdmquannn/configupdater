package main

import (
	"slices"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
	"github.com/ngdmquannn/configupdater/internal/component"
	"github.com/ngdmquannn/configupdater/internal/manifest"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

// verifyJobs builds every target again with the rendered Component and
// checks that each container ends up with the rendered args and env. This
// catches an overlay that doesn't list components: [app-config] and a test
// operation that fails because the overlay moved the container.
func verifyJobs(checkout *manifest.Checkout, h component.Header, jobs []renderJob, problems map[string][]validate.Violation) {
	for _, j := range jobs {
		problem := func(workload, msg string) {
			problems[j.dir] = append(problems[j.dir], validate.Violation{Workload: workload, Rule: validate.RuleRender, Message: msg})
		}
		files, err := component.Files(h, j.patches)
		if err != nil {
			problem("", err.Error())
			continue
		}
		rm, err := checkout.BuildWith(j.dir, files)
		if err != nil {
			problem("", "the rendered Component doesn't build: "+err.Error())
			continue
		}
		for _, p := range j.patches {
			got, err := manifest.Workloads(rm, v1alpha1.Workload{Kind: p.Workload.Kind, Name: p.Workload.Name, Container: p.Container})
			if err != nil || len(got) != 1 || !applied(got[0], p) {
				problem(p.Workload.Name, "the Component isn't applied; add components: [app-config] to "+j.dir+"/kustomization.yaml")
			}
		}
	}
}

// applied reports whether c ends with the rendered args and has every
// rendered env name.
func applied(c manifest.Container, p component.Patch) bool {
	n := len(p.Out.Args)
	if len(c.Args) < n || !slices.Equal(c.Args[len(c.Args)-n:], p.Out.Args) {
		return false
	}
	for _, e := range p.Out.Env {
		if !slices.Contains(c.Env, e.Name) {
			return false
		}
	}
	return true
}
