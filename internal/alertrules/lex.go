package alertrules

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// minResolution is the shortest subquery step an expression may use.
const minResolution = time.Minute

// pairs names each kind of bracket by its opening character.
var pairs = map[byte]string{'(': "parentheses", '[': "brackets", '{': "braces"}

var openerOf = map[byte]byte{')': '(', ']': '[', '}': '{'}

// frame is one open bracket, or the whole expression at the bottom of the
// stack. hasSub and pending find nested subqueries: a subquery whose
// operand already holds one multiplies the samples it reads past maxRange.
type frame struct {
	open    byte
	start   int  // index of the opening character
	hasSub  bool // a subquery is somewhere inside
	pending bool // an operand holding a subquery came after the last operator
	nested  bool // for [: pending was set in the enclosing frame when it opened
}

// checkExpr runs lexExpr and also rejects ranges or subqueries longer than
// maxRange, a Prometheus duration such as 7d, and subqueries without a
// step of at least a minute.
func checkExpr(expr, maxRange string) error {
	return lexExpr(expr, func(text string) error { return checkRange(text, maxRange) })
}

// lexExpr reads expr with a small PromQL lexer, without parsing it. It
// requires parentheses, brackets and braces to balance outside strings and
// comments, so the scope wrap around expr can't be closed from inside it.
// It rejects __name__ matchers other than = with a string, and nested
// subqueries. It passes the text between each [ and ] to onRange, when
// onRange isn't nil.
func lexExpr(expr string, onRange func(text string) error) error {
	stack := []frame{{}}
	top := func() *frame { return &stack[len(stack)-1] }
	expectName := false // inside braces, at a label name
	modifier := false   // after offset or @, where a sign isn't an operator
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if c == '#' {
			i = endOfComment(expr, i) - 1
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			continue
		}
		wasModifier := modifier
		modifier = false
		switch {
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
				if err := checkMatcher(expr, name, end+1); err != nil {
					return err
				}
			}
			i, expectName = end, false
		case isNameStart(c):
			end := i
			for end+1 < len(expr) && isNameChar(expr[end+1]) {
				end++
			}
			word := expr[i : end+1]
			switch {
			case expectName:
				if err := checkMatcher(expr, word, end+1); err != nil {
					return err
				}
			case word == "and" || word == "or" || word == "unless":
				top().pending = false
			case word == "offset":
				modifier = true
			}
			i, expectName = end, false
		case c == '(' || c == '[' || c == '{':
			stack = append(stack, frame{open: c, start: i, nested: top().pending})
			expectName = c == '{'
		case c == ')' || c == ']' || c == '}':
			open := openerOf[c]
			if len(stack) == 1 || top().open != open {
				return fmt.Errorf("expr has unbalanced %s", pairs[open])
			}
			f := *top()
			stack = stack[:len(stack)-1]
			sub := f.hasSub
			if c == ']' {
				text := expr[f.start+1 : i]
				if onRange != nil {
					if err := onRange(text); err != nil {
						return err
					}
				}
				if sub = strings.Contains(text, ":"); sub && f.nested {
					return errors.New("nested subqueries are not allowed")
				}
			}
			if sub {
				top().hasSub, top().pending = true, true
			}
			expectName = false
		case c == ',':
			top().pending = false
			expectName = top().open == '{'
		case c == '@':
			modifier, expectName = true, false
		case strings.IndexByte("+-*/%^=!<>", c) >= 0:
			if !wasModifier || (c != '+' && c != '-') {
				top().pending = false
			}
			expectName = false
		default:
			expectName = false
		}
	}
	if len(stack) > 1 {
		return fmt.Errorf("expr has unbalanced %s", pairs[top().open])
	}
	return nil
}
