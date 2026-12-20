package main

import (
	"runtime/debug"
	"strings"
	"testing"
)

const testCommit = "85c737d1a2b3c4d5e6f708192a3b4c5d6e7f8091"

// buildInfo returns BuildInfo for a module at version with the given
// key/value build settings.
func buildInfo(version string, settings ...string) *debug.BuildInfo {
	bi := &debug.BuildInfo{Main: debug.Module{Path: "github.com/ngdmquannn/configupdater", Version: version}}
	for i := 0; i+1 < len(settings); i += 2 {
		bi.Settings = append(bi.Settings, debug.BuildSetting{Key: settings[i], Value: settings[i+1]})
	}
	return bi
}

func TestResolveVersion(t *testing.T) {
	tests := []struct {
		name                        string
		ldVersion, ldCommit, ldDate string
		bi                          *debug.BuildInfo
		ok                          bool
		want                        string
	}{
		{
			name:      "release build",
			ldVersion: "v0.1.1", ldCommit: testCommit, ldDate: "2026-12-21T10:00:00Z",
			bi: buildInfo("(devel)"), ok: true,
			want: "configupdater v0.1.1 (commit 85c737d1a2b3, 2026-12-21T10:00:00Z)",
		},
		{
			name: "go install at a tag",
			bi:   buildInfo("v0.1.1"), ok: true,
			want: "configupdater v0.1.1",
		},
		{
			name: "devel without settings",
			bi:   buildInfo("(devel)"), ok: true,
			want: "configupdater devel",
		},
		{
			name: "empty module version",
			bi:   buildInfo(""), ok: true,
			want: "configupdater devel",
		},
		{
			name: "no build info",
			ok:   false,
			want: "configupdater devel",
		},
		{
			name: "go build in a dirty checkout",
			bi: buildInfo("v0.1.1-0.20261221100000-85c737d1a2b3+dirty",
				"vcs.revision", testCommit, "vcs.time", "2026-12-21T10:00:00Z", "vcs.modified", "true"),
			ok:   true,
			want: "configupdater v0.1.1-0.20261221100000-85c737d1a2b3+dirty (commit 85c737d1a2b3-dirty, 2026-12-21T10:00:00Z)",
		},
		{
			name: "clean checkout",
			bi:   buildInfo("(devel)", "vcs.revision", testCommit, "vcs.modified", "false"),
			ok:   true,
			want: "configupdater devel (commit 85c737d1a2b3)",
		},
		{
			name:      "ldflags beat build info per field",
			ldVersion: "v0.1.1", ldDate: "2026-12-21T10:00:00Z",
			bi:   buildInfo("v0.0.9", "vcs.revision", testCommit, "vcs.time", "2020-01-01T00:00:00Z"),
			ok:   true,
			want: "configupdater v0.1.1 (commit 85c737d1a2b3, 2026-12-21T10:00:00Z)",
		},
		{
			name:     "ldflags commit beats vcs.revision",
			ldCommit: "0123456789abcdef0123456789abcdef01234567",
			bi:       buildInfo("v0.1.1", "vcs.revision", testCommit),
			ok:       true,
			want:     "configupdater v0.1.1 (commit 0123456789ab)",
		},
		{
			name:     "vcs.modified does not mark an ldflags commit",
			ldCommit: testCommit,
			bi:       buildInfo("v0.1.1", "vcs.revision", "0123456789abcdef0123456789abcdef01234567", "vcs.modified", "true"),
			ok:       true,
			want:     "configupdater v0.1.1 (commit 85c737d1a2b3)",
		},
		{
			name:     "short commit is not padded",
			ldCommit: "85c737d",
			bi:       buildInfo("v0.1.1"), ok: true,
			want: "configupdater v0.1.1 (commit 85c737d)",
		},
		{
			name: "date without a commit is not shown",
			bi:   buildInfo("v0.1.1", "vcs.time", "2026-12-21T10:00:00Z"),
			ok:   true,
			want: "configupdater v0.1.1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveVersion(tt.ldVersion, tt.ldCommit, tt.ldDate, tt.bi, tt.ok).String()
			if got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

// stubBuildInfo makes versionCommand read bi for the rest of the test.
func stubBuildInfo(t *testing.T, bi *debug.BuildInfo) {
	t.Helper()
	orig := readBuildInfo
	readBuildInfo = func() (*debug.BuildInfo, bool) { return bi, bi != nil }
	t.Cleanup(func() { readBuildInfo = orig })
}

func TestRunVersion(t *testing.T) {
	stubBuildInfo(t, buildInfo("v0.1.1", "vcs.revision", testCommit))
	for _, name := range []string{"version", "--version", "-version"} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runCmd(t, name)
			if code != exitOK || stderr != "" {
				t.Fatalf("exit %d, stderr %q; want 0 and no stderr", code, stderr)
			}
			if want := "configupdater v0.1.1 (commit 85c737d1a2b3)\n"; stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
		})
	}
}

func TestRunVersionExtraArgs(t *testing.T) {
	for _, args := range [][]string{{"version", "x"}, {"--version", "x"}, {"-version", "x"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, stdout, stderr := runCmd(t, args...)
			if code != exitUsage || stdout != "" {
				t.Fatalf("exit %d, stdout %q; want 2 and no stdout", code, stdout)
			}
			if want := "configupdater version: version takes no arguments\n"; stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
		})
	}
}

func TestRunVersionHelp(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		t.Run(flag, func(t *testing.T) {
			code, stdout, stderr := runCmd(t, "version", flag)
			if code != exitOK || stdout != "" {
				t.Fatalf("exit %d, stdout %q; want 0 and no stdout", code, stdout)
			}
			if !strings.HasPrefix(stderr, "usage: configupdater version") {
				t.Errorf("stderr = %q, want version usage", stderr)
			}
		})
	}
}

func TestRunVersionUnknownFlag(t *testing.T) {
	code, stdout, stderr := runCmd(t, "version", "-bogus")
	if code != exitUsage || stdout != "" {
		t.Fatalf("exit %d, stdout %q; want 2 and no stdout", code, stdout)
	}
	if !strings.Contains(stderr, "flag provided but not defined: -bogus") ||
		!strings.Contains(stderr, "usage: configupdater version") {
		t.Errorf("stderr = %q, want the flag error and version usage", stderr)
	}
}

func TestOtherCommandsRejectVersionFlag(t *testing.T) {
	if code, _, _ := runCmd(t, "lint", "--version"); code != exitUsage {
		t.Errorf("lint --version: exit %d, want 2", code)
	}
}
