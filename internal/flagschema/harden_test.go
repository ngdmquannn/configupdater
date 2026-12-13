package flagschema

import (
	"strings"
	"testing"
)

func TestParseIsStrict(t *testing.T) {
	for doc, want := range map[string]string{
		`{"FLAGS": ["a"]}`:                 `"FLAGS"`,
		`{"flags": ["a"], "flags": ["b"]}`: "twice",
		`null`:                             "object",
		`{}`:                               "no flags",
		`{"flags": [], "env": []}`:         "no flags",
		`{"flags": ["-port"]}`:             "dash",
		`{"env": ["FEATURE-X"]}`:           "env name",
		`{"flags": null}`:                  "list",
	} {
		_, err := Parse([]byte(doc))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%s) = %v, want error containing %q", doc, err, want)
		}
	}
}

func TestParseRejectsOversize(t *testing.T) {
	doc := `{"flags": ["a"]}` + strings.Repeat(" ", MaxSize)
	if _, err := Parse([]byte(doc)); err == nil || !strings.Contains(err.Error(), "64 KiB") {
		t.Fatalf("Parse = %v, want a size error", err)
	}
}
