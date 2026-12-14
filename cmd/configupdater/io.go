package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/ngdmquannn/configupdater/internal/manifest"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

// maxInput is the size limit every input file shares: app-config.yaml, flag
// schemas and ConfigUpdater files are all capped at 64 KiB.
const maxInput = 64 << 10

// readLimited reads at most maxInput+1 bytes, so the parsers can report an
// oversized file without reading all of it.
func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- the path is the file the user asked to lint
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxInput+1))
}

// usageErrorFor prints a usage or I/O error for a subcommand and returns the
// matching exit code.
func usageErrorFor(stderr io.Writer, cmd, format string, args ...any) int {
	fmt.Fprintf(stderr, "configupdater "+cmd+": "+format+"\n", args...)
	return exitUsage
}

// printLines prints each line of err as "prefix: line".
func printLines(w io.Writer, prefix string, err error) {
	for _, line := range strings.Split(err.Error(), "\n") {
		fmt.Fprintf(w, "%s: %s\n", prefix, line)
	}
}

// printViolations prints one "prefix: environment/workload/key: message"
// line per violation.
func printViolations(w io.Writer, prefix string, vs []validate.Violation) {
	for _, v := range vs {
		fmt.Fprintf(w, "%s: %s\n", prefix, v)
	}
}

func hasProblems(problems map[string][]validate.Violation) bool {
	for _, vs := range problems {
		if len(vs) > 0 {
			return true
		}
	}
	return false
}

// report prints every problem, tagged with the environment, and returns how
// many there were.
func report(w io.Writer, problems map[string][]validate.Violation, env string) int {
	n := 0
	for _, prefix := range slices.Sorted(maps.Keys(problems)) {
		vs := slices.Clone(problems[prefix])
		for i := range vs {
			if vs[i].Environment == "" {
				vs[i].Environment = env
			}
		}
		validate.Sort(vs)
		vs = slices.Compact(vs)
		printViolations(w, prefix, vs)
		n += len(vs)
	}
	return n
}

// displayPath returns p, or p quoted when it has anything but printable
// ASCII, the rule internal/validate uses for names. A target directory is
// named by whoever writes the repository, so this keeps a newline or a
// terminal escape in its name from forging or hiding an output line.
func displayPath(p string) string {
	for _, r := range p {
		if r < 0x20 || r > 0x7e {
			return strconv.Quote(p)
		}
	}
	return p
}

// printState prints the state line of one target directory, such as
// "shard-1/app-config: written".
func printState(w io.Writer, dir, state string) {
	fmt.Fprintf(w, "%s: %s\n", displayPath(dir+"/"+manifest.ComponentDir), state)
}
