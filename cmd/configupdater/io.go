package main

import (
	"fmt"
	"io"
	"os"
	"strings"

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
