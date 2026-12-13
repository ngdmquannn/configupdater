package validate

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Limits from the proposal's Validation rules.
const (
	MaxValueBytes = 256
	MaxEntries    = 64
)

// Rule identifiers, stable for scripts that read the output.
const (
	RuleName            = "name"
	RuleValue           = "value"
	RuleLimit           = "limit"
	RuleReservedEnv     = "reserved-env"
	RuleCredential      = "credential"
	RuleUnknownWorkload = "unknown-workload"
	RuleSchema          = "schema"
)

// finding is what a rule reports about one entry.
type finding struct{ rule, message string }

// rule checks one entry and returns nil when it passes.
type rule func(name, value string) *finding

var (
	flagNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	envNameRE  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	// Common token prefixes and private key headers. A safety net only;
	// the primary control is a secret scanner in CI.
	credentialRE = regexp.MustCompile(`^(glpat-|gh[opsur]_|github_pat_|xox[abposr]-|sk_live_)|\bAKIA[0-9A-Z]{16}\b|-----BEGIN [A-Z ]*PRIVATE KEY-----`)

	reservedExact  = []string{"JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS", "_JAVA_OPTIONS", "NODE_OPTIONS", "GODEBUG", "PATH", "HOME"}
	reservedPrefix = []string{"LD_", "DYLD_", "SSL_CERT_"}
	reservedSuffix = []string{"_PROXY"}
)

// Rule sets per entry kind. Value rules are shared by flags and env.
var (
	valueRules       = []rule{valueSize, valueCharacters, valueReference, valueCredential}
	flagRules        = append([]rule{nameMatches("flag", flagNameRE)}, valueRules...)
	envRules         = append([]rule{nameMatches("env", envNameRE), reservedEnv}, valueRules...)
	passthroughRules = []rule{nameMatches("passthrough", flagNameRE)}
)

func failf(rule, format string, args ...any) *finding {
	return &finding{rule, fmt.Sprintf(format, args...)}
}

// nameMatches rejects names that don't match re, with a specific message for
// a leading dash, which is rejected rather than stripped.
func nameMatches(kind string, re *regexp.Regexp) rule {
	return func(name, _ string) *finding {
		if bare := strings.TrimLeft(name, "-"); bare != name && bare != "" {
			return failf(RuleName, "%s name starts with a dash; write %q, argTemplate adds the dashes", kind, bare)
		}
		if !re.MatchString(name) {
			return failf(RuleName, "%s name must match %s", kind, re)
		}
		return nil
	}
}

func valueSize(_, value string) *finding {
	if len(value) > MaxValueBytes {
		return failf(RuleValue, "value is %d bytes; the limit is %d", len(value), MaxValueBytes)
	}
	return nil
}

func valueCharacters(_, value string) *finding {
	for _, r := range value {
		switch {
		case unicode.IsControl(r):
			return failf(RuleValue, "value contains a control character (%U)", r)
		case isBidi(r):
			return failf(RuleValue, "value contains a bidirectional formatting character (%U)", r)
		}
	}
	return nil
}

// isBidi reports the Unicode bidirectional formatting characters.
func isBidi(r rune) bool {
	return r == '\u061c' || r == '\u200e' || r == '\u200f' ||
		('\u202a' <= r && r <= '\u202e') || ('\u2066' <= r && r <= '\u2069')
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
