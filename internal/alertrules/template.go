package alertrules

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/template/parse"
)

// templateDefs are the variables Prometheus defines before every
// annotation template.
const templateDefs = "{{$labels := .Labels}}{{$externalLabels := .ExternalLabels}}{{$externalURL := .ExternalURL}}{{$value := .Value}}"

// templateFuncs are the functions an annotation may call: Prometheus's
// template functions without query and tmpl and the ones that only serve
// their results (args, first, label, value, strvalue, sortByLabel), and
// Go's builtins without call, print, println and slice, which can split a
// character. The parser only checks
// that a name is present.
var templateFuncs = funcSet(`humanize humanize1024 humanizeDuration humanizePercentage humanizeTimestamp
	toTime title toUpper toLower match reReplaceAll safeHtml pathPrefix externalURL graphLink tableLink
	parseDuration stripPort stripDomain now and or not len index printf eq ne lt le gt ge html js urlquery`)

// scalarFuncs return a string, a number or a bool, never a value that
// holds the dot. Only they may appear in the pipeline of an if or a with,
// whose dot would otherwise grow with every level of nesting.
var scalarFuncs = funcSet(`humanize humanize1024 humanizeDuration humanizePercentage humanizeTimestamp
	title toUpper toLower match reReplaceAll safeHtml pathPrefix externalURL graphLink tableLink
	parseDuration stripPort stripDomain now not len printf eq ne lt le gt ge html js urlquery`)

func funcSet(names string) map[string]any {
	m := map[string]any{}
	for _, name := range strings.Fields(names) {
		m[name] = true
	}
	return m
}

// growing are the functions whose output can be several times longer than
// their input. Fed into each other, through a pipeline or the dot of a
// with, they grow it exponentially, so a pipeline may call one of them and
// a with may call none.
var growing = map[string]bool{"printf": true, "reReplaceAll": true, "html": true, "js": true, "urlquery": true, "graphLink": true, "tableLink": true}

// defNodes is how many nodes templateDefs adds to the start of the tree.
var defNodes = func() int {
	trees, err := parse.Parse("defs", templateDefs, "{{", "}}")
	if err != nil {
		panic(err)
	}
	return len(trees["defs"].Root.Nodes)
}()

var templateErrorPrefix = regexp.MustCompile(`^template: [^:]*:[0-9]+:( [0-9]+:)? ?`)

// checkTemplate parses an annotation as Prometheus would. Prometheus
// expands it on every evaluation, so besides keeping out functions such as
// query, which would run PromQL with Prometheus's own access, it allows
// only text, actions, if and with, and pipelines of field accesses,
// constants and allowed functions, and it bounds what the annotation can
// expand to (see walker).
func checkTemplate(text string) error {
	trees, err := parse.Parse("annotation", templateDefs+text, "{{", "}}", templateFuncs)
	if err != nil {
		return fmt.Errorf("%s", templateErrorPrefix.ReplaceAllString(err.Error(), ""))
	}
	if len(trees) != 1 {
		return errors.New("define and block are not allowed")
	}
	w := &walker{}
	if err := w.nodes(trees["annotation"].Root.Nodes[defNodes:], dataDot); err != nil {
		return err
	}
	if w.total > maxEstimate {
		return fmt.Errorf("can expand to more than %d KiB with %d KiB label values; print fewer labels or escape less", maxEstimate>>10, labelBytes>>10)
	}
	return nil
}

// walker checks every node and adds up the most each can print. Every
// node runs at most once, because range is rejected.
type walker struct{ total int64 }

func (w *walker) nodes(nodes []parse.Node, dot int64) error {
	for _, n := range nodes {
		if err := w.node(n, dot); err != nil {
			return err
		}
	}
	return nil
}

// node checks n. dot is the size of the dot, or dataDot.
func (w *walker) node(n parse.Node, dot int64) error {
	switch n := n.(type) {
	case *parse.TextNode:
		w.total = capped(w.total + int64(len(n.Text)))
	case *parse.CommentNode:
	case *parse.ActionNode:
		size, err := w.pipe(n.Pipe, dot, false, false)
		w.total = capped(w.total + size)
		return err
	case *parse.IfNode:
		return w.branch(&n.BranchNode, dot, false)
	case *parse.WithNode:
		return w.branch(&n.BranchNode, dot, true)
	case *parse.ListNode:
		return w.nodes(n.Nodes, dot)
	case *parse.RangeNode:
		return errors.New("range is not allowed")
	case *parse.TemplateNode:
		return errors.New("template is not allowed")
	default:
		return fmt.Errorf("%s is not allowed", n)
	}
	return nil
}

// branch checks an if or a with. Both of its lists count, and in a with
// the dot of the first list is the value of the pipeline.
func (w *walker) branch(b *parse.BranchNode, dot int64, with bool) error {
	size, err := w.pipe(b.Pipe, dot, true, with)
	if err != nil {
		return err
	}
	inner := dot
	if with {
		inner = size
	}
	if err := w.node(b.List, inner); err != nil {
		return err
	}
	if b.ElseList != nil {
		return w.node(b.ElseList, dot)
	}
	return nil
}

// pipe checks a pipeline and returns the most it can print. branch is
// true for the pipeline of an if or a with, and with for a with.
func (w *walker) pipe(p *parse.PipeNode, dot int64, branch, with bool) (int64, error) {
	if len(p.Decl) > 0 || p.IsAssign {
		return 0, errors.New("variable declarations and assignments are not allowed")
	}
	n := 0
	var size int64
	for i, c := range p.Cmds {
		name, err := checkCommand(c)
		if err != nil {
			return 0, err
		}
		if branch {
			if err := checkBranchCommand(name, c); err != nil {
				return 0, err
			}
		}
		if growing[name] {
			n++
		}
		if size, err = commandSize(c, name, dot, size, i > 0); err != nil {
			return 0, err
		}
	}
	switch {
	case with && n > 0:
		return 0, errors.New("with may not call printf, reReplaceAll, html, js, urlquery, graphLink or tableLink")
	case n > 1:
		return 0, errors.New("a pipeline may call only one of printf, reReplaceAll, html, js, urlquery, graphLink and tableLink")
	}
	return size, nil
}
