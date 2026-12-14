package main

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ngdmquannn/configupdater/internal/component"
)

// headerDigest is the only digest shape a header may record, besides empty.
var headerDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// headerFromTargets picks the source and digest that render --check compares
// against when neither --source nor --digest is given. It reads the header
// of each job's directory in order (jobs are sorted) and takes the first one
// that is usable. The header is unverified input: anyone who can write the
// repository can write it. So want's ConfigUpdater and Environment, which
// come from the ConfigUpdater file, are kept, and a header that names
// something else is never used. The returned reasons say, per directory,
// why its header is unusable; those directories are out of date. Pass only
// directories that manifest.Targets returned: ReadHeader trusts the path.
func headerFromTargets(gitops string, want component.Header, repository string, jobs []renderJob) (component.Header, map[string]string) {
	reasons := map[string]string{}
	picked := false
	for _, j := range jobs {
		got, err := component.ReadHeader(filepath.Join(gitops, j.dir))
		reason := headerProblem(got, err, want, repository)
		if reason != "" {
			reasons[j.dir] = reason
			continue
		}
		if !picked {
			want.Source, want.Digest = got.Source, got.Digest
			picked = true
		}
	}
	return want, reasons
}

// headerProblem returns why got can't be compared against, or "" if it can.
func headerProblem(got component.Header, err error, want component.Header, repository string) string {
	switch {
	case errors.Is(err, component.ErrNoHeader):
		return "no header"
	case err != nil:
		return "malformed header"
	case got.ConfigUpdater != want.ConfigUpdater:
		return "header names another ConfigUpdater"
	case got.Environment != want.Environment:
		return "header names another environment"
	case !fromRepository(got.Source, repository):
		return "header names another source"
	case got.Digest != "" && !headerDigest.MatchString(got.Digest):
		return "header has a malformed digest"
	}
	return ""
}

// fromRepository reports whether source is a reference into repository, or
// the laptop default that render writes without --source. A tag or digest
// must follow the repository, so a repository whose name only starts the
// same way doesn't count.
func fromRepository(source, repository string) bool {
	if source == "" || source == localSource {
		return true
	}
	rest, ok := strings.CutPrefix(source, repository)
	return ok && repository != "" && (rest == "" || strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, "@"))
}
