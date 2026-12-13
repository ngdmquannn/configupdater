package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ngdmquannn/configupdater/internal/appconfig"
	"github.com/ngdmquannn/configupdater/internal/flagschema"
	"github.com/ngdmquannn/configupdater/internal/validate"
)

const lintUsage = `usage: configupdater lint [--environment ENV] [--schema FILE --container NAME] FILE

Checks an app-config.yaml against the validation rules and, with --schema,
against the flag schema of the image that runs container NAME.
Exit status: 0 no problems, 1 problems found, 2 usage or I/O error.
`

func lint(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, lintUsage) }
	environment := fs.String("environment", "", "check only the defaults and this environment")
	schemaPath := fs.String("schema", "", "flag schema JSON of the image")
	container := fs.String("container", "", "container in workloads that runs the image")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() != 1 {
		return usageError(stderr, "lint takes exactly one file")
	}
	if (*schemaPath == "") != (*container == "") {
		return usageError(stderr, "--schema and --container must be used together")
	}
	file := fs.Arg(0)

	data, err := readLimited(file, appconfig.MaxSize)
	if err != nil {
		return usageError(stderr, "%v", err)
	}
	cfg, err := appconfig.Parse(data)
	if err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			fmt.Fprintf(stdout, "%s: %s\n", file, line)
		}
		return exitViolations
	}

	var envs []string
	if *environment != "" {
		envs = []string{*environment}
		if _, ok := cfg.Overrides[*environment]; !ok {
			fmt.Fprintf(stderr, "configupdater lint: note: no overrides for %q; checked the defaults only\n", *environment)
		}
	}
	violations := validate.AppConfig(cfg, envs...)

	if *schemaPath != "" {
		if _, ok := cfg.Workloads[*container]; !ok {
			return usageError(stderr, "container %q is not in workloads", *container)
		}
		schemaData, err := readLimited(*schemaPath, flagschema.MaxSize)
		if err != nil {
			return usageError(stderr, "%v", err)
		}
		schema, err := flagschema.Parse(schemaData)
		if err != nil {
			return usageError(stderr, "%s: %v", *schemaPath, err)
		}
		violations = append(violations, validate.EachEnvironment(cfg, envs,
			func(_ string, merged map[string]appconfig.WorkloadConfig) []validate.Violation {
				return flagschema.Check(schema, "", *container, merged[*container])
			})...)
		validate.Sort(violations)
	}

	for _, v := range violations {
		fmt.Fprintf(stdout, "%s: %s\n", file, v)
	}
	if len(violations) > 0 {
		return exitViolations
	}
	return exitOK
}

func usageError(stderr io.Writer, format string, args ...any) int {
	fmt.Fprintf(stderr, "configupdater lint: "+format+"\n", args...)
	return exitUsage
}

// readLimited reads at most limit+1 bytes, so the parsers can report an
// oversized file without reading all of it.
func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- the path is the file the user asked to lint
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit+1))
}
