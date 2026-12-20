package alertrules

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/template/parse"
	"unicode/utf8"
)

// numberRE is the only form of number constant allowed: exponents, hex,
// octal, binary, characters and complex numbers print far longer than
// they're written, or not at all as they look.
var numberRE = regexp.MustCompile(`^-?[0-9]{1,12}(\.[0-9]{1,3})?$`)

func stringArg(args []parse.Node, i int) (string, bool) {
	if i >= len(args) {
		return "", false
	}
	s, ok := args[i].(*parse.StringNode)
	if !ok {
		return "", false
	}
	return s.Text, true
}

// checkReplace requires reReplaceAll to take a constant pattern that
// can't match an empty string and a constant replacement with at most one
// $ reference, so its output grows at most by the replacement per match.
func checkReplace(args []parse.Node) error {
	pattern, ok1 := stringArg(args, 1)
	repl, ok2 := stringArg(args, 2)
	if !ok1 || !ok2 {
		return errors.New("reReplaceAll needs a constant pattern and replacement")
	}
	re, err := regexp.Compile(pattern)
	switch {
	case err != nil:
		return fmt.Errorf("reReplaceAll: %w", err)
	case re.MatchString(""):
		return errors.New("reReplaceAll pattern must not match an empty string")
	case strings.Count(repl, "$") > 1:
		return errors.New("reReplaceAll replacement may use $ at most once")
	}
	return nil
}

// maxFormatPadding caps the widths and precisions of one printf format,
// added up.
const maxFormatPadding = 16

// checkFormat allows printf verbs with widths and precisions of at most
// two digits, float precisions of one digit, at most maxFormatPadding of
// them added up, and no width, precision or argument index taken from the
// arguments.
func checkFormat(f string) error {
	number := func(i int) (int, int) {
		n := 0
		for ; i < len(f) && f[i] >= '0' && f[i] <= '9'; i++ {
			n = min(n*10+int(f[i]-'0'), 1000)
		}
		return i, n
	}
	total := 0
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			continue
		}
		i++
		flags := i
		for i < len(f) && strings.IndexByte("+-# 0", f[i]) >= 0 {
			i++
		}
		hash := strings.Contains(f[flags:i], "#")
		i, width := number(i)
		prec := 0
		if i < len(f) && f[i] == '.' {
			i, prec = number(i + 1)
		}
		switch {
		case i < len(f) && (f[i] == '*' || f[i] == '['):
			return errors.New("printf widths, precisions and argument indexes must be written as numbers")
		case width > 99 || prec > 99:
			return errors.New("printf widths and precisions are limited to two digits")
		case prec > 9 && i < len(f) && strings.IndexByte("eEfFgG", f[i]) >= 0:
			return errors.New("printf float precision is limited to one digit")
		case i < len(f) && (f[i] == 'c' || f[i] == 'U'):
			return errors.New("printf %c and %U are not allowed; they can print any character")
		case hash && i < len(f) && (f[i] == 'x' || f[i] == 'X'):
			return errors.New("printf %#x and %#X are not allowed; they write 0x before every byte")
		}
		total += width + prec
	}
	if total > maxFormatPadding {
		return fmt.Errorf("printf: the widths and precisions of one format add up to %d; the limit is %d", total, maxFormatPadding)
	}
	return nil
}

// checkBranchCommand allows, in the pipeline of an if or a with, only a
// field or variable access, a constant, or a call to a function in
// scalarFuncs.
func checkBranchCommand(name string, c *parse.CommandNode) error {
	if name != "" {
		if scalarFuncs[name] == nil {
			return fmt.Errorf("if and with may not call %s; it doesn't return a string or a number", name)
		}
		return nil
	}
	switch c.Args[0].(type) {
	case *parse.FieldNode, *parse.VariableNode, *parse.StringNode, *parse.NumberNode, *parse.BoolNode:
		return nil
	}
	return fmt.Errorf("if and with may not take %s", c.Args[0])
}

// checkCommand checks one command of a pipeline and returns the function
// it calls, if any.
func checkCommand(c *parse.CommandNode) (string, error) {
	name := ""
	if id, ok := c.Args[0].(*parse.IdentifierNode); ok {
		name = id.Ident
	}
	switch name {
	case "printf":
		format, ok := stringArg(c.Args, 1)
		if !ok {
			return "", errors.New("printf needs a constant format")
		}
		if err := checkFormat(format); err != nil {
			return "", err
		}
	case "reReplaceAll":
		if err := checkReplace(c.Args); err != nil {
			return "", err
		}
	}
	for _, a := range c.Args[min(1, len(c.Args)):] {
		if err := checkArg(a); err != nil {
			return "", err
		}
	}
	if name == "" {
		return "", checkArg(c.Args[0])
	}
	return name, nil
}

func checkArg(a parse.Node) error {
	switch a := a.(type) {
	case *parse.StringNode:
		// Halves of a character pass characters() but print as one.
		if !utf8.ValidString(a.Text) {
			return errors.New("a string in the template is not valid UTF-8")
		}
		if msg := characters("a string in the template", a.Text, true); msg != "" {
			return errors.New(msg)
		}
		return nil
	case *parse.NumberNode:
		if !numberRE.MatchString(a.Text) {
			return fmt.Errorf("number %s must be a plain decimal such as 0.95, with at most 12 digits before the point and 3 after", a.Text)
		}
		return nil
	case *parse.FieldNode, *parse.VariableNode, *parse.DotNode, *parse.BoolNode, *parse.IdentifierNode:
		return nil
	case *parse.PipeNode:
		return errors.New("parenthesized pipelines are not allowed as arguments")
	default:
		return fmt.Errorf("argument %s is not allowed", a)
	}
}
