package alertrules

import (
	"strings"
	"testing"
)

// Each case passed the size estimate while expanding past maxExpanded:
// checkTemplate must reject it or its real expansion must fit.
func TestCheckMatchesExpansion(t *testing.T) {
	for _, c := range []struct{ text, unit string }{
		{strings.Repeat(`{{ printf "%# x" $labels.l0 }}`, 15), "a"},
		{strings.Repeat(`{{ $labels.l0 | toUpper }}`, 30), "\u0390"},
		{strings.Repeat(`{{ $labels.l0 | title }}`, 30), "\u0390 "},
		{strings.Repeat(`{{pathPrefix}}`, 73), "a"},
	} {
		if checkTemplate(c.text) != nil {
			continue
		}
		if n, _ := expandedSize(c.text, worstData(1, c.unit), maxExpanded); n > maxExpanded {
			t.Errorf("checkTemplate accepted %.60q…, which expands past %d bytes with labels of %q", c.text, maxExpanded, c.unit)
		}
	}
}

// Constants and printf verbs must not print control or format characters.
func TestTemplateRejectsHiddenCharacters(t *testing.T) {
	for _, text := range []string{"{{ \"\\u202e\" }}", "{{ printf \"a\\u200bb\" }}", `{{ printf "%c" 8238 }}`, `{{ printf "%U" 1 }}`, "{{ eq $labels.a \"\\x01\" }}"} {
		if checkTemplate(text) == nil {
			t.Errorf("checkTemplate accepted %q", text)
		}
	}
	if err := checkTemplate("{{ printf \"%s\\n\" $labels.a }}"); err != nil {
		t.Errorf("a newline in a constant: %v", err)
	}
}
