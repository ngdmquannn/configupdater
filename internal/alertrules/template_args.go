package alertrules

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/template/parse"
)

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

// checkFormat allows printf verbs with widths and precisions of at most
// two digits, and no width, precision or argument index taken from the
// arguments.
func checkFormat(f string) error {
	digits := func(i int) (int, int) {
		n := 0
		for ; i < len(f) && f[i] >= '0' && f[i] <= '9'; i++ {
			n++
		}
		return i, n
	}
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			continue
		}
		i++
		for i < len(f) && strings.IndexByte("+-# 0", f[i]) >= 0 {
			i++ // flags
		}
		i, width := digits(i)
		prec := 0
		if i < len(f) && f[i] == '.' {
			i, prec = digits(i + 1)
		}
		switch {
		case i < len(f) && (f[i] == '*' || f[i] == '['):
			return errors.New("printf widths, precisions and argument indexes must be written as numbers")
		case width > 2 || prec > 2:
			return errors.New("printf widths and precisions are limited to two digits")
		}
	}
	return nil
}
