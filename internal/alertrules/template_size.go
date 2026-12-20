package alertrules

import (
	"fmt"
	"strings"
	"text/template/parse"
)

// The size estimate assumes label values, external labels and the
// external URL of at most labelBytes, and rejects an annotation estimated
// past maxEstimate. That leaves a margin below the 64 KiB the
// documentation promises, which the tests hold real output to.
// Prometheus doesn't limit label values by default, so the bound is a
// multiple of the data, not an absolute size.
const (
	labelBytes  = 1 << 10
	valueBytes  = 340 // a sample value; %f prints 1e308 with 309 digits
	scalarBytes = 64  // humanize and the other functions with short output
	maxEstimate = 48 << 10
)

// dataDot is the dot at the top of the template: the whole alert data.
const dataDot = -1

// capped keeps estimates from overflowing; anything past maxEstimate
// fails anyway.
func capped(n int64) int64 { return min(n, maxEstimate+1) }

// commandSize returns the most a command can print. piped is the size of
// the value the previous command passes, when hasPiped.
func commandSize(c *parse.CommandNode, name string, dot, piped int64, hasPiped bool) (int64, error) {
	if name == "" {
		size, whole, err := valueSize(c.Args[0], dot)
		if err == nil && whole {
			err = wholeError(c.Args[0])
		}
		return size, err
	}
	var sizes []int64
	for j, a := range c.Args[1:] {
		size, whole, err := valueSize(a, dot)
		if err != nil {
			return 0, err
		}
		takesMap := j == 0 && (name == "index" || name == "len")
		if whole && !takesMap {
			return 0, wholeError(a)
		}
		sizes = append(sizes, size)
	}
	if hasPiped {
		sizes = append(sizes, piped)
	}
	return capped(funcSize(name, c.Args, sizes)), nil
}

func wholeError(n parse.Node) error {
	return fmt.Errorf("%s holds every label or the whole alert; print one label, such as $labels.pod", n)
}

// valueSize returns the most an argument can print, and whole when it is
// a map of labels or the whole alert data, which only index and len take.
func valueSize(n parse.Node, dot int64) (size int64, whole bool, err error) {
	switch n := n.(type) {
	case *parse.StringNode:
		return int64(len(n.Text)), false, nil
	case *parse.NumberNode:
		// checkArg allows at most 16 characters; %.9f adds 10 and a
		// mismatched verb such as %!q(float64=...) about 16.
		return int64(len(n.Text)) + 32, false, nil
	case *parse.BoolNode:
		return 5, false, nil
	case *parse.DotNode:
		return max(dot, 0), dot == dataDot, nil
	case *parse.VariableNode:
		root := map[string]int64{"$labels": wholeMap, "$externalLabels": wholeMap, "$value": valueBytes, "$externalURL": labelBytes, "$": dataDot}
		size, whole := chase(root[n.Ident[0]], n.Ident[1:])
		return size, whole, nil
	case *parse.FieldNode:
		size, whole := chase(dot, n.Ident)
		return size, whole, nil
	case *parse.IdentifierNode:
		return capped(funcSize(n.Ident, nil, nil)), false, nil
	}
	return 0, false, fmt.Errorf("argument %s is not allowed", n)
}

// wholeMap stands for a map of labels while chasing fields.
const wholeMap = -2

// chase follows field names from a value: the alert data, a map of
// labels or a scalar of the given size.
func chase(v int64, fields []string) (int64, bool) {
	for _, f := range fields {
		switch {
		case v == dataDot && (f == "Labels" || f == "ExternalLabels"):
			v = wholeMap
		case v == dataDot && f == "Value":
			v = valueBytes
		default:
			v = labelBytes // a label value or the external URL
		}
	}
	return max(v, 0), v < 0
}

// funcSize returns the most name can print given its argument nodes and
// the sizes of its arguments.
func funcSize(name string, args []parse.Node, sizes []int64) int64 {
	var sum, most int64
	for _, s := range sizes {
		sum, most = sum+s, max(most, s)
	}
	switch name {
	case "humanize", "humanize1024", "humanizeDuration", "humanizePercentage", "humanizeTimestamp", "toTime":
		return scalarBytes
	case "now", "parseDuration", "len", "match", "not", "eq", "ne", "lt", "le", "gt", "ge":
		return 32
	case "title", "toUpper", "toLower":
		// Full special casing turns U+0390, 2 bytes, into 3 runes of 6.
		return 3 * sum
	case "js":
		return 6*sum + 8*int64(len(sizes)) // \u003C for <
	case "html":
		return 5*sum + 8*int64(len(sizes)) // &#34; for "
	case "urlquery":
		return 3*sum + 8*int64(len(sizes)) // %3C for <
	case "graphLink", "tableLink":
		return labelBytes + 3*sum + 32
	case "externalURL", "pathPrefix", "index":
		return labelBytes // pathPrefix is the path of the external URL
	case "and", "or":
		return most
	case "reReplaceAll":
		repl, _ := stringArg(args, 2)
		return sizes[len(sizes)-1]*int64(len(repl)+2) + 64 // every match is at least a byte
	case "printf":
		format, _ := stringArg(args, 1)
		return int64(len(format)) + maxFormatPadding + formatFactor(format)*(sum-int64(len(format))) + 32*int64(len(sizes)+strings.Count(format, "%"))
	}
	return sum // safeHtml, stripPort, stripDomain
}

// formatFactor is how many times longer than an argument one verb of f
// can print it: %q and %#v quote, %x and % x write hex. checkFormat
// rejects %#x, which writes 0x before every byte.
func formatFactor(f string) int64 {
	switch {
	case strings.Contains(f, "q") || strings.Contains(f, "#"):
		return 4
	case strings.ContainsAny(f, "xX"):
		return 3
	}
	return 1
}
