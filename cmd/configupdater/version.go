package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime/debug"
	"strings"
)

// Set by goreleaser with -X main.version=... and so on; empty in other
// builds, which fall back to the build information Go embeds.
var version, commit, date string

// readBuildInfo is replaced in tests.
var readBuildInfo = debug.ReadBuildInfo

const versionUsage = `usage: configupdater version

Prints the version, commit and commit date of this build.
Exit status: 0 printed, 2 usage error.
`

// shortCommit is how many characters of the commit hash are shown.
const shortCommit = 12

// buildVersion describes the build that is running. Commit and Date are
// empty when unknown.
type buildVersion struct{ Version, Commit, Date string }

// resolveVersion combines the values goreleaser sets with -X and the build
// information Go embeds. Each field is resolved on its own, and a value set
// with -X wins.
func resolveVersion(ldVersion, ldCommit, ldDate string, bi *debug.BuildInfo, ok bool) buildVersion {
	settings := map[string]string{}
	modVersion := ""
	if ok && bi != nil {
		modVersion = bi.Main.Version
		for _, s := range bi.Settings {
			settings[s.Key] = s.Value
		}
	}
	b := buildVersion{Version: ldVersion, Commit: ldCommit, Date: ldDate}
	if b.Version == "" {
		b.Version = modVersion
		// go build in a checkout reports (devel) when it can't stamp a version.
		if b.Version == "" || b.Version == "(devel)" {
			b.Version = "devel"
		}
	}
	if len(b.Commit) > shortCommit {
		b.Commit = b.Commit[:shortCommit]
	}
	// vcs.modified describes the tree vcs.revision names, so it only marks
	// that commit, never one set with -X.
	if rev := settings["vcs.revision"]; b.Commit == "" && rev != "" {
		b.Commit = rev[:min(len(rev), shortCommit)]
		if settings["vcs.modified"] == "true" {
			b.Commit += "-dirty"
		}
	}
	if b.Date == "" {
		b.Date = settings["vcs.time"]
	}
	return b
}

// String formats b as "configupdater VERSION (commit REV, DATE)", leaving
// out the parenthesis when the commit is unknown.
func (b buildVersion) String() string {
	var s strings.Builder
	s.WriteString("configupdater " + b.Version)
	if b.Commit != "" {
		s.WriteString(" (commit " + b.Commit)
		if b.Date != "" {
			s.WriteString(", " + b.Date)
		}
		s.WriteString(")")
	}
	return s.String()
}

func versionCommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, versionUsage) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() != 0 {
		return usageErrorFor(stderr, "version", "version takes no arguments")
	}
	bi, ok := readBuildInfo()
	fmt.Fprintln(stdout, resolveVersion(version, commit, date, bi, ok))
	return exitOK
}
