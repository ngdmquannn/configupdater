// Command configupdater is the ConfigUpdater command line tool.
package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// Exit codes shared by every subcommand.
const (
	exitOK         = 0
	exitViolations = 1
	exitUsage      = 2
)

// command runs one subcommand with the arguments that follow its name.
type command func(args []string, stdout, stderr io.Writer) int

// commands maps a subcommand name to its implementation.
var commands = map[string]command{
	"lint":          lint,
	"render":        renderCommand,
	"render-alerts": renderAlertsCommand,
	"version":       versionCommand,
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUsage
	}
	// Aliases, left out of the usage line. Only the first argument counts,
	// so "lint --version" is still a lint usage error.
	switch args[0] {
	case "--version", "-version":
		return versionCommand(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		usage(stderr)
		return exitOK
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "configupdater: unknown command %q\n", args[0])
		usage(stderr)
		return exitUsage
	}
	return cmd(args[1:], stdout, stderr)
}

func usage(w io.Writer) {
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Fprintln(w, "usage: configupdater <command> [arguments]")
	if len(names) > 0 {
		fmt.Fprintf(w, "commands: %s\n", strings.Join(names, ", "))
	}
}
