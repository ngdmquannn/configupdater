package strictyaml

import (
	"bytes"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestCheckDocument(t *testing.T) {
	cases := map[string]struct{ doc, want string }{
		"ok":                 {"a: 1\nb: [x, y]\n", ""},
		"trailing ---":       {"a: 1\n---\n", ""},
		"empty":              {"", "file is empty"},
		"not a mapping":      {"- a\n", "file must be a YAML mapping with groups"},
		"empty document":     {"---\n", "file must be a YAML mapping with groups"},
		"two documents":      {"a: 1\n---\nb: 2\n", "file must contain exactly one YAML document"},
		"alias":              {"a: &x 1\nb: 2\nc: *x\n", "line 1: YAML anchors and aliases are not allowed"},
		"alias on line 3":    {"a: 1\nb: 2\nc: &x 3\n", "line 3: YAML anchors and aliases are not allowed"},
		"merge key":          {"a: {b: 1}\nc:\n  <<: {d: 2}\n", "line 3: YAML merge keys (<<) are not allowed"},
		"binary":             {"a: !!binary aGk=\n", `line 1: YAML tag "!!binary" is not allowed`},
		"custom tag":         {"a: !x 1\n", `line 1: YAML tag "!x" is not allowed`},
		"null key":           {"~: 1\n", "line 1: keys must be non-empty names"},
		"empty key":          {"'': 1\n", "line 1: keys must be non-empty names"},
		"syntax error":       {"a: [\n", "did not find expected node content"},
		"syntax no prefix":   {"a: [\n", ""},
		"nested sequence ok": {"a:\n  - {b: 1}\n", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := CheckDocument([]byte(c.doc), "groups")
			switch {
			case name == "syntax no prefix":
				if err == nil || strings.HasPrefix(err.Error(), "yaml:") {
					t.Fatalf("CheckDocument = %v, want an error without the yaml: prefix", err)
				}
			case c.want == "" && err != nil:
				t.Fatalf("CheckDocument = %v, want nil", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("CheckDocument = %v, want %q", err, c.want)
			}
		})
	}
}

func TestReadableError(t *testing.T) {
	type inner struct {
		A string `yaml:"a"`
	}
	dec := yaml.NewDecoder(bytes.NewReader([]byte("a: x\nb: 1\nc: 2\n")))
	dec.KnownFields(true)
	var v inner
	err := ReadableError(dec.Decode(&v))
	want := "line 2: unknown field b\nline 3: unknown field c"
	if err == nil || err.Error() != want {
		t.Fatalf("ReadableError = %q, want %q", err, want)
	}
}
