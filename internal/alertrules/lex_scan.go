package alertrules

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
)

// skipString returns the index of the quote that closes the string starting
// at i. Backslash escapes count in "..." and '...' strings, not in `...`.
// Like Prometheus, only a backtick string may span lines.
func skipString(expr string, i int) (int, error) {
	quote := expr[i]
	for j := i + 1; j < len(expr); j++ {
		switch {
		case expr[j] == '\\' && quote != '`':
			j++ // an escaped newline is still a newline
			if j < len(expr) && expr[j] == '\n' {
				return 0, errors.New("expr has an unterminated string")
			}
		case expr[j] == '\n' && quote != '`':
			return 0, errors.New("expr has an unterminated string")
		case expr[j] == quote:
			return j, nil
		}
	}
	return 0, errors.New("expr has an unterminated string")
}

// checkMatcher requires a matcher on __name__, whose operator follows at
// expr[i] after spaces and comments, to be = with a string. Any other
// operator can select many metric names at once.
func checkMatcher(expr, name string, i int) error {
	if name != "__name__" {
		return nil
	}
	i = skipBlank(expr, i)
	if i < len(expr) && expr[i] == '=' && (i+1 == len(expr) || expr[i+1] != '~') {
		if j := skipBlank(expr, i+1); j < len(expr) && strings.IndexByte("\"'`", expr[j]) >= 0 {
			return nil
		}
	}
	return errors.New("__name__ matchers must be = with a string")
}

// skipBlank returns the index of the first character at or after i that
// is neither white space nor part of a comment.
func skipBlank(expr string, i int) int {
	for i < len(expr) {
		switch expr[i] {
		case ' ', '\t', '\n', '\r':
			i++
		case '#':
			i = endOfComment(expr, i)
		default:
			return i
		}
	}
	return i
}

// endOfComment returns the index of the line break that ends the comment
// starting at i, or len(expr). Like Prometheus, \r ends it as well as \n.
func endOfComment(expr string, i int) int {
	for i < len(expr) && expr[i] != '\n' && expr[i] != '\r' {
		i++
	}
	return i
}

// checkRange checks the text between [ and ]: a range such as 5m, or a
// subquery such as 1h:1m.
func checkRange(text, maxRange string) error {
	show := "[" + text + "]"
	rng, step, subquery := strings.Cut(strings.TrimSpace(text), ":")
	d, err := v1alpha1.ParseDuration(strings.TrimSpace(rng))
	if err != nil {
		return fmt.Errorf("range %s must be a duration such as [5m] or [1h:1m]", show)
	}
	if limit, err := v1alpha1.ParseDuration(maxRange); err != nil || d > limit {
		return fmt.Errorf("range %s is longer than spec.alerts.maxRange %s", show, maxRange)
	}
	if !subquery {
		return nil
	}
	if res, err := v1alpha1.ParseDuration(strings.TrimSpace(step)); err != nil || res < minResolution {
		return fmt.Errorf("subquery %s needs a resolution of at least 1m", show)
	}
	return nil
}

func isNameStart(c byte) bool {
	return c == '_' || c == ':' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isNameChar(c byte) bool { return isNameStart(c) || (c >= '0' && c <= '9') }
