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
// why its header is unusable or differs from the first usable one; those
// directories are out of date. Pass only directories that manifest.Targets
// returned: ReadHeader trusts the path.
func headerFromTargets(gitops string, want component.Header, repository string, jobs []renderJob) (component.Header, map[string]string, error) {
	reasons := map[string]string{}
	first := ""
	for _, j := range jobs {
		got, err := component.ReadHeader(filepath.Join(gitops, j.dir))
		reason, err := headerProblem(got, err, want, repository)
		switch {
		case err != nil:
			return component.Header{}, nil, err
		case reason != "":
			reasons[j.dir] = reason
		case first == "":
			want.Source, want.Digest = got.Source, got.Digest
			first = j.dir
		case got.Source != want.Source || got.Digest != want.Digest:
			reasons[j.dir] = "header differs from " + displayPath(first)
		}
	}
	return want, reasons, nil
}

// headerProblem returns why got can't be compared against, or "" if it can.
// readErr is ReadHeader's error; one that is neither ErrNoHeader nor
// ErrMalformedHeader is returned as an I/O error.
func headerProblem(got component.Header, readErr error, want component.Header, repository string) (string, error) {
	switch {
	case errors.Is(readErr, component.ErrNoHeader):
		return "no header", nil
	case errors.Is(readErr, component.ErrMalformedHeader):
		return "malformed header", nil
	case readErr != nil:
		return "", readErr
	case got.ConfigUpdater != want.ConfigUpdater:
		return "header names another ConfigUpdater", nil
	case got.Environment != want.Environment:
		return "header names another environment", nil
	case !usableSource(got, repository):
		return "header names another source", nil
	case got.Digest != "" && !headerDigest.MatchString(got.Digest):
		return "header has a malformed digest", nil
	}
	return "", nil
}

// usableSource reports whether h's source is the laptop default that render
// writes without --source and --digest (local with an empty digest), empty,
// the repository itself, or the repository followed by a tag or digest. A
// repository whose name only starts the same way doesn't count.
func usableSource(h component.Header, repository string) bool {
	switch {
	case h.Source == localSource:
		return h.Digest == ""
	case h.Source == "":
		return true
	}
	rest, ok := strings.CutPrefix(h.Source, repository)
	return ok && repository != "" && (rest == "" || strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, "@"))
}
