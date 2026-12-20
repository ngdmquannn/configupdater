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
// Go's builtins without call, print and println. The parser only checks
// that a name is present.
var templateFuncs = funcSet(`humanize humanize1024 humanizeDuration humanizePercentage humanizeTimestamp
	toTime title toUpper toLower match reReplaceAll safeHtml pathPrefix externalURL graphLink tableLink
	parseDuration stripPort stripDomain now and or not len index slice printf eq ne lt le gt ge html js urlquery`)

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
// constants and allowed functions. Variables, range, define, template and
// block are rejected, and printf and reReplaceAll only take arguments
// whose output stays close to the size of their input.
func checkTemplate(text string) error {
	trees, err := parse.Parse("annotation", templateDefs+text, "{{", "}}", templateFuncs)
	if err != nil {
		return fmt.Errorf("%s", templateErrorPrefix.ReplaceAllString(err.Error(), ""))
	}
	if len(trees) != 1 {
		return errors.New("define and block are not allowed")
	}
	return checkNodes(trees["annotation"].Root.Nodes[defNodes:])
}

func checkNodes(nodes []parse.Node) error {
	for _, n := range nodes {
		if err := checkNode(n); err != nil {
			return err
		}
	}
	return nil
}

func checkNode(n parse.Node) error {
	switch n := n.(type) {
	case *parse.TextNode, *parse.CommentNode:
		return nil
	case *parse.ActionNode:
		return checkPipe(n.Pipe, false, false)
	case *parse.IfNode:
		return checkBranch(&n.BranchNode, false)
	case *parse.WithNode:
		return checkBranch(&n.BranchNode, true)
	case *parse.ListNode:
		return checkNodes(n.Nodes)
	case *parse.RangeNode:
		return errors.New("range is not allowed")
	case *parse.TemplateNode:
		return errors.New("template is not allowed")
	default:
		return fmt.Errorf("%s is not allowed", n)
	}
}

func checkBranch(b *parse.BranchNode, with bool) error {
	if err := checkPipe(b.Pipe, true, with); err != nil {
		return err
	}
	if err := checkNode(b.List); err != nil {
		return err
	}
	if b.ElseList != nil {
		return checkNode(b.ElseList)
	}
	return nil
}

// checkPipe checks a pipeline. branch is true for the pipeline of an if or
// a with, and with for a with.
func checkPipe(p *parse.PipeNode, branch, with bool) error {
	if len(p.Decl) > 0 || p.IsAssign {
		return errors.New("variable declarations and assignments are not allowed")
	}
	n := 0
	for _, c := range p.Cmds {
		name, err := checkCommand(c)
		if err != nil {
			return err
		}
		if branch {
			if err := checkBranchCommand(name, c); err != nil {
				return err
			}
		}
		if growing[name] {
			n++
		}
	}
	switch {
	case with && n > 0:
		return errors.New("with may not call printf, reReplaceAll, html, js, urlquery, graphLink or tableLink")
	case n > 1:
		return errors.New("a pipeline may call only one of printf, reReplaceAll, html, js, urlquery, graphLink and tableLink")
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
	case *parse.FieldNode, *parse.VariableNode, *parse.DotNode, *parse.StringNode, *parse.NumberNode, *parse.BoolNode, *parse.IdentifierNode:
		return nil
	case *parse.PipeNode:
		return errors.New("parenthesized pipelines are not allowed as arguments")
	default:
		return fmt.Errorf("argument %s is not allowed", a)
	}
}
