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
		{`{{with pathPrefix}}` + strings.Repeat(`{{.}}`, 195) + `{{end}}`, "a"},
		{strings.Repeat(`{{title $labels.l1 | printf "%# x"}}`, 7), "\u0390 "},
		// A complex constant prints both parts in full under %f.
		{`{{with $labels.l1}}` + strings.Repeat(`{{.}}`, 50) + `{{end}}` +
			`{{with 1e308+1e308i}}` + strings.Repeat(`{{printf "%f" .}}`, 40) + `{{end}}`, "a"},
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

func TestTemplateNumberConstants(t *testing.T) {
	for _, text := range []string{"{{ 1e308 }}", "{{ 0x10 }}", "{{ 0o17 }}", "{{ 0b101 }}", "{{ 1i }}", "{{ 1e308+1e308i }}",
		"{{ 1234567890123 }}", "{{ 1.2345 }}", "{{ 1_000 }}", "{{ 'a' }}"} {
		if checkTemplate(text) == nil {
			t.Errorf("checkTemplate accepted %s", text)
		}
	}
	for _, text := range []string{"{{ 1.5 }}", "{{ -3 }}", "{{ if gt $value 0.95 }}x{{ end }}", "{{ 123456789012.125 }}"} {
		if err := checkTemplate(text); err != nil {
			t.Errorf("checkTemplate(%s) = %v", text, err)
		}
	}
}

// Halves of a UTF-8 sequence pass characters() as U+FFFD each, but print
// next to each other as U+202E.
func TestTemplateRejectsSplitCharacters(t *testing.T) {
	for _, text := range []string{`{{"\xe2\x80"}}{{"\xae"}}evil`, `{{slice "\u2020" 0 2}}{{slice "\u00ae" 1}}evil`} {
		if checkTemplate(text) == nil {
			t.Errorf("checkTemplate accepted %s", text)
		}
	}
}

// checkTemplate keeps a margin: an estimate over 48 KiB fails, while the
// tests hold real output to 64 KiB.
func TestTemplateEstimateMargin(t *testing.T) {
	text := strings.Repeat(`{{ $labels.l0 }}`, 50) // about 50 KiB
	if err := checkTemplate(text); err == nil || !strings.Contains(err.Error(), "48 KiB") {
		t.Errorf("checkTemplate = %v, want the 48 KiB limit", err)
	}
}
