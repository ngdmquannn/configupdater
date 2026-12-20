// Package strictyaml checks that a YAML file is one plain mapping: no
// anchors, aliases, merge keys or explicit tags, which would let a value
// read differently from how it looks. The AppConfig and alert rule parsers
// share it.
package strictyaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// allowedTags are the YAML tags a scalar may resolve to. Explicit tags such
// as !!binary or !custom are rejected so values always keep their text.
var allowedTags = map[string]bool{"!!str": true, "!!int": true, "!!float": true, "!!bool": true, "!!null": true, "!!timestamp": true}

// CheckDocument requires one YAML mapping, allowing empty documents after
// it (a trailing ---), and checks every node with checkNode. shape names
// the top-level keys the error for any other root mentions, such as
// "apiVersion, kind and workloads".
func CheckDocument(data []byte, shape string) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("file is empty")
		}
		return ReadableError(err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return errors.New("file must be a YAML mapping with " + shape)
	}
	for {
		var extra yaml.Node
		err := dec.Decode(&extra)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || !isEmptyDocument(&extra) {
			return errors.New("file must contain exactly one YAML document")
		}
	}
	return checkNode(&doc)
}

func isEmptyDocument(n *yaml.Node) bool {
	return len(n.Content) == 0 || (len(n.Content) == 1 && n.Content[0].Tag == "!!null" && n.Content[0].Value == "")
}

// checkNode rejects anchors, aliases, merge keys, null or empty keys and
// explicit tags anywhere in the tree.
func checkNode(n *yaml.Node) error {
	switch {
	case n.Kind == yaml.AliasNode || n.Anchor != "":
		return fmt.Errorf("line %d: YAML anchors and aliases are not allowed", n.Line)
	case n.Kind == yaml.ScalarNode && !allowedTags[n.Tag]:
		return fmt.Errorf("line %d: YAML tag %q is not allowed", n.Line, n.Tag)
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			switch {
			case key.Tag == "!!merge":
				return fmt.Errorf("line %d: YAML merge keys (<<) are not allowed", key.Line)
			case key.Kind != yaml.ScalarNode || key.Tag == "!!null" || key.Value == "":
				return fmt.Errorf("line %d: keys must be non-empty names", key.Line)
			}
		}
	}
	for _, child := range n.Content {
		if err := checkNode(child); err != nil {
			return err
		}
	}
	return nil
}

// ReadableError turns a YAML decoding error into one line per problem,
// without the library prefix or internal Go type names.
func ReadableError(err error) error {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		return errors.New(strings.TrimPrefix(err.Error(), "yaml: "))
	}
	lines := make([]string, len(te.Errors))
	for i, e := range te.Errors {
		e = goTypeRE.ReplaceAllString(e, "")
		lines[i] = strings.Replace(e, "field ", "unknown field ", 1)
	}
	return errors.New(strings.Join(lines, "\n"))
}

var goTypeRE = regexp.MustCompile(` (not found )?in type \S+`)
