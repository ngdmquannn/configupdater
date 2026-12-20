package v1alpha1

import (
	"strings"
	"testing"
)

func TestLoadRejectsInvalidSpec(t *testing.T) {
	workload := "{kind: Deployment, name: api, container: api}"
	cases := map[string][2]string{
		"name and selector":        {workload, "{kind: Deployment, name: api, nameSelector: 'a*', container: api}"},
		"no name":                  {workload, "{kind: Deployment, container: api}"},
		"bad kind":                 {workload, "{kind: ReplicaSet, name: api, container: api}"},
		"lowercase kind":           {workload, "{kind: job, name: api, container: api}"},
		"kind with group":          {workload, "{kind: batch/Job, name: api, container: api}"},
		"no container":             {workload, "{kind: Deployment, name: api}"},
		"name twice":               {workload, "{kind: Deployment, name: api, container: api, render: {argTemplate: ['--{name}={name}']}}"},
		"no value":                 {workload, "{kind: Deployment, name: api, container: api, render: {argTemplate: ['--{name}']}}"},
		"render as":                {workload, "{kind: Deployment, name: api, container: api, render: {as: Yaml}}"},
		"schema check":             {workload, "{kind: Deployment, name: api, container: api, schemaCheck: Strict}"},
		"bad selector":             {workload, "{kind: Deployment, nameSelector: '[', container: api}"},
		"absolute path":            {"path: overlays/dev", "path: /etc"},
		"dotdot path":              {"path: overlays/dev", "path: overlays/../../x"},
		"bad path glob":            {"path: overlays/dev", "path: 'overlays/['"},
		"no environment":           {"environment: dev", "environment: ''"},
		"bad mode":                 {"mode: Direct", "mode: Push"},
		"pull request no provider": {"mode: Direct", "mode: PullRequest"},
		"no seq group":             {"(?P<seq>[0-9]+)", "([0-9]+)"},
		"bad interval":             {"environment: dev", "environment: dev\n  interval: soon"},
		"bad policy glob":          {"environment: dev", "environment: dev\n  policy: {allowFlags: ['[']}"},
		"environment newline":      {"environment: dev", "environment: \"dev\\npatches: []\""},
		"environment upper":        {"environment: dev", "environment: Dev"},
		"bad name":                 {"name: x,", "name: 'x/y',"},
		"bad container":            {workload, "{kind: Deployment, name: api, container: a/b}"},
		"value before name":        {workload, "{kind: Deployment, name: api, container: api, render: {argTemplate: ['{value}={name}']}}"},
		"value token first":        {workload, "{kind: Deployment, name: api, container: api, render: {argTemplate: ['{value}', '--{name}']}}"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(minimal, c[0], c[1], 1)
			if doc == minimal {
				t.Fatalf("replacement %q not found", c[0])
			}
			if _, err := Load([]byte(doc)); err == nil {
				t.Fatal("Load succeeded, want error")
			}
		})
	}
}

func TestLoadNoTargets(t *testing.T) {
	doc := minimal[:strings.Index(minimal, "  targets:")] + "  targets: []\n"
	if _, err := Load([]byte(doc)); err == nil || !strings.Contains(err.Error(), "targets") {
		t.Fatalf("Load = %v, want an error about targets", err)
	}
}

func TestLoadAcceptsJobKinds(t *testing.T) {
	for _, kind := range []string{"Job", "CronJob"} {
		doc := strings.Replace(minimal, "{kind: Deployment, name: api, container: api}", "{kind: "+kind+", name: api, container: api}", 1)
		if doc == minimal {
			t.Fatal("workload not found in minimal")
		}
		cu, err := Load([]byte(doc))
		if err != nil || cu.Spec.Targets[0].Workloads[0].Kind != kind {
			t.Errorf("Load(kind %s) = %v", kind, err)
		}
	}
}
