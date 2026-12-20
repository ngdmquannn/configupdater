package validate

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

const maxValueBytes = 256

// Rule identifiers, for callers that need to tell violations apart.
const (
	RuleName            = "name"
	RuleValue           = "value"
	RuleLimit           = "limit"
	RuleReservedEnv     = "reserved-env"
	RuleEnvCollision    = "env-collision"
	RuleCredential      = "credential"
	RuleUnknownWorkload = "unknown-workload"
	RuleSchema          = "schema"
	RulePolicy          = "policy"
	RulePassthrough     = "passthrough"
	RuleDuplicate       = "duplicate"
	RuleRender          = "render"
	RuleUnselected      = "unselected"
	RuleAlertPolicy     = "alert-policy"
)

// finding is what a rule reports about one entry.
type finding struct{ rule, message string }

// rule checks one entry and returns nil when it passes.
type rule func(name, value string) *finding

var (
	flagNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	envNameRE  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	// Common token prefixes, AWS key IDs, JWTs and private key headers,
	// anywhere in the value. A safety net only; the primary control is a
	// secret scanner in CI.
	credentialRE = regexp.MustCompile(`(^|[^A-Za-z0-9_-])` +
		`(glpat-|gldt-|glrt-|glcbt-|glsoat-|gh[opsur]_|github_pat_|xox[abposr]-|xapp-|npm_|sk_(live|test)_|AIza)[A-Za-z0-9_-]{4,}` +
		`|\bAKIA[0-9A-Z]{16}\b` +
		`|\beyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.` +
		`|-----BEGIN [A-Z ]*PRIVATE KEY-----`)

	// Names that change how a process loads code, trusts TLS or reaches
	// the network.
	reservedExact = []string{
		"JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS", "_JAVA_OPTIONS", "NODE_OPTIONS", "NODE_EXTRA_CA_CERTS",
		"GODEBUG", "PATH", "HOME", "GLIBC_TUNABLES", "GCONV_PATH", "SSLKEYLOGFILE", "BASH_ENV",
		"PYTHONPATH", "PYTHONSTARTUP", "PERL5OPT", "RUBYOPT",
	}
	reservedPrefix = []string{"LD_", "DYLD_", "SSL_CERT_"}
	reservedSuffix = []string{"_PROXY"}
)

var (
	flagName = nameMatches("flag", flagNameRE)
	envName  = nameMatches("env", envNameRE)

	// Rule sets per entry kind. Value rules are shared by flags and env.
	valueRules       = []rule{valueSize, valueCharacters, valueReference, valueCredential}
	flagRules        = append([]rule{flagName}, valueRules...)
	envRules         = append([]rule{envName, reservedEnv}, valueRules...)
	passthroughRules = []rule{nameMatches("passthrough", flagNameRE)}
)

// FlagNameError reports whether name is a valid flag or passthrough name.
func FlagNameError(name string) error { return asError(flagName(name, "")) }

// EnvNameError reports whether name is a valid env name.
func EnvNameError(name string) error { return asError(envName(name, "")) }

func asError(f *finding) error {
	if f == nil {
		return nil
	}
	return errors.New(f.message)
}

func failf(rule, format string, args ...any) *finding {
	return &finding{rule, fmt.Sprintf(format, args...)}
}

// nameMatches rejects names that don't match re, with a specific message for
// a leading dash, which is rejected rather than stripped.
func nameMatches(kind string, re *regexp.Regexp) rule {
	return func(name, _ string) *finding {
		if bare := strings.TrimLeft(name, "-"); bare != name && bare != "" {
			return failf(RuleName, "%s name starts with a dash; write %q, argTemplate adds the dashes", kind, display(bare))
		}
		if !re.MatchString(name) {
			return failf(RuleName, "%s name must match %s", kind, re)
		}
		return nil
	}
}

func valueSize(_, value string) *finding {
	if len(value) > maxValueBytes {
		return failf(RuleValue, "value is %d bytes; the limit is %d", len(value), maxValueBytes)
	}
	return nil
}

func valueCharacters(_, value string) *finding {
	for _, r := range value {
		switch {
		case r == '\n' || r == '\r':
			return failf(RuleValue, "value contains a line break; write it on one line (use >- for a folded YAML block)")
		case unicode.IsControl(r):
			return failf(RuleValue, "value contains a control character (%U)", r)
		case unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp):
			// Cf covers the bidirectional formatting characters as well as
			// zero-width and other invisible characters.
			return failf(RuleValue, "value contains an invisible or formatting character (%U)", r)
		}
	}
	return nil
}

func valueReference(_, value string) *finding {
	if strings.Contains(value, "$(") {
		return failf(RuleValue, `value contains "$("; list the variable under passthrough instead`)
	}
	return nil
}

func valueCredential(_, value string) *finding {
	if credentialRE.MatchString(value) {
		return failf(RuleCredential, "value looks like a credential; keep it in a Secret and list its name under passthrough")
	}
	return nil
}

func reservedEnv(name, _ string) *finding {
	upper := strings.ToUpper(name)
	if matchesAny(upper, reservedExact, func(s, p string) bool { return s == p }) ||
		matchesAny(upper, reservedPrefix, strings.HasPrefix) ||
		matchesAny(upper, reservedSuffix, strings.HasSuffix) {
		return failf(RuleReservedEnv, "%s is a reserved environment variable and can't be set", name)
	}
	return nil
}

func matchesAny(s string, patterns []string, match func(s, pattern string) bool) bool {
	for _, p := range patterns {
		if match(s, p) {
			return true
		}
	}
	return false
}
