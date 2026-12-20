package alertrules

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
)

// minResolution is the shortest subquery step an expression may use.
const minResolution = time.Minute

// pairs names each kind of bracket by its opening character.
var pairs = map[byte]string{'(': "parentheses", '[': "brackets", '{': "braces"}

var openerOf = map[byte]byte{')': '(', ']': '[', '}': '{'}

// checkExpr runs lexExpr and also rejects ranges or subqueries longer than
// maxRange, a Prometheus duration such as 7d, and subqueries without a
// step of at least a minute.
func checkExpr(expr, maxRange string) error {
	return lexExpr(expr, func(text string) error { return checkRange(text, maxRange) })
}

// lexExpr reads expr with a small PromQL lexer, without parsing it. It
// requires parentheses, brackets and braces to balance outside strings and
// comments, so the scope wrap around expr can't be closed from inside it,
// and rejects __name__ regex matchers. It passes the text between each [
// and ] to onRange, when onRange isn't nil.
func lexExpr(expr string, onRange func(text string) error) error {
	var (
		stack      []byte
		start      int  // where the innermost [ is
		expectName bool // inside braces, at a label name
	)
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case c == '#':
			// Like Prometheus, a comment ends at \r as well as \n.
			for i+1 < len(expr) && expr[i+1] != '\n' && expr[i+1] != '\r' {
				i++
			}
		case c == '"' || c == '\'' || c == '`':
			end, err := skipString(expr, i)
			if err != nil {
				return err
			}
			if expectName {
				name := expr[i+1 : end]
				if strings.Contains(name, `\`) {
					return errors.New("quoted label names must not contain escape sequences")
				}
				if err := checkMatcher(name, expr[end+1:]); err != nil {
					return err
				}
			}
			i, expectName = end, false
		case isNameStart(c):
			end := i
			for end+1 < len(expr) && isNameChar(expr[end+1]) {
				end++
			}
			if expectName {
				if err := checkMatcher(expr[i:end+1], expr[end+1:]); err != nil {
					return err
				}
			}
			i, expectName = end, false
		case c == '(' || c == '[' || c == '{':
			stack = append(stack, c)
			if c == '[' {
				start = i
			}
			expectName = c == '{'
		case c == ')' || c == ']' || c == '}':
			open := openerOf[c]
			if len(stack) == 0 || stack[len(stack)-1] != open {
				return fmt.Errorf("expr has unbalanced %s", pairs[open])
			}
			stack = stack[:len(stack)-1]
			if c == ']' && onRange != nil {
				if err := onRange(expr[start+1 : i]); err != nil {
					return err
				}
			}
			expectName = false
		case c == ',':
			expectName = len(stack) > 0 && stack[len(stack)-1] == '{'
		case c != ' ' && c != '\t' && c != '\n':
			expectName = false
		}
	}
	if len(stack) > 0 {
		return fmt.Errorf("expr has unbalanced %s", pairs[stack[len(stack)-1]])
	}
	return nil
}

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

// checkMatcher rejects a __name__ matcher whose operator, at the start of
// rest after spaces, is a regex match.
func checkMatcher(name, rest string) error {
	rest = strings.TrimLeft(rest, " \t\n")
	if name == "__name__" && (strings.HasPrefix(rest, "=~") || strings.HasPrefix(rest, "!~")) {
		return errors.New("__name__ regex matchers are not allowed")
	}
	return nil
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
