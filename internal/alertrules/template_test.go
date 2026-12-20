package alertrules

import (
	"bytes"
	"strings"
	"testing"
	"text/template"
)

// secCheck edits the first alert of the example and returns what Check
// reports, as "rule: message" lines.
func secCheck(t *testing.T, edit func(r *Rule)) []string {
	t.Helper()
	f := parseExample(t)
	edit(&f.Groups[1].Rules[0])
	var out []string
	for _, v := range Check(testSpec(), f) {
		out = append(out, v.Key+": "+v.Message)
	}
	return out
}

// Prometheus expands annotations on every evaluation, so a template that
// amplifies its output can exhaust its memory.
func TestTemplateRejectsAmplifiers(t *testing.T) {
	for _, b := range []string{
		`{{$a := printf "%01000000d" 0}}{{$b := print $a $a $a $a $a $a $a $a $a $a}}{{$c := print $b $b $b $b $b $b $b $b $b $b}}{{$d := print $c $c $c $c $c $c $c $c $c $c}}{{print $d $d $d $d $d $d $d $d $d $d}}`,
		`{{reReplaceAll "(.*)" "$1$1$1$1$1$1$1$1$1$1" (reReplaceAll "(.*)" "$1$1$1$1$1$1$1$1$1$1" (reReplaceAll "(.*)" "$1$1$1$1$1$1$1$1$1$1" (printf "%01000000d" 0)))}}`,
		`{{range 1000000000000}}{{range 1000000000000}}x{{end}}{{end}}`,
		`{{ printf "%01000000d" 0 }}`,
		`{{ printf "%.100f" $value }}`,
		`{{ printf "%*d" 1000000 0 }}`,
		`{{ printf "%[1]*d" 1000000 }}`,
		`{{ printf $labels.format 0 }}`,
		`{{ print $value }}`,
		`{{ println $value }}`,
		`{{ $x := $value }}`,
		`{{ $value = 1 }}`,
		`{{ define "x" }}a{{ end }}{{ template "x" }}`,
		`{{ block "x" . }}a{{ end }}`,
		`{{ reReplaceAll "a" "$1$2" $labels.x }}`,
		`{{ reReplaceAll "a" $labels.r $labels.x }}`,
		`{{ reReplaceAll "x*" "aaaaaaaa" $labels.x }}`,
		`{{ len ($labels.x) }}`,
		`{{ $labels.x | js | js | js | js }}`,
		`{{ $labels.x | printf "%x" | printf "%x" }}`,
		`{{ with printf "%x" $labels.x }}{{ printf "%x" . }}{{ end }}`,
		// args builds a map holding the dot; with re-binds the dot to it, so
		// 34 levels print 4^34 copies of the alert data.
		strings.Repeat(`{{with args . . . .}}`, 34) + `{{.}}` + strings.Repeat(`{{end}}`, 34),
		`{{ sortByLabel "x" . }}`,
		`{{ first . }}`,
		`{{ label "x" . }}`,
		`{{ value . }}`,
		`{{ strvalue . }}`,
		// with and if take only field accesses and calls returning a scalar.
		`{{ with and . . }}{{ . }}{{ end }}`,
		`{{ with or $labels $labels }}{{ . }}{{ end }}`,
		`{{ with index $labels "pod" }}{{ . }}{{ end }}`,
		`{{ with slice $labels.pod 1 }}{{ . }}{{ end }}`,
		`{{ with toTime 1 }}{{ . }}{{ end }}`,
		`{{ if and $labels.a $labels.b }}x{{ end }}`,
	} {
		if vs := secCheck(t, func(r *Rule) { r.Annotations["description"] = b }); len(vs) == 0 {
			t.Errorf("Check accepted amplifying annotation %q", b)
		}
	}
	// A scaled-down first payload: about 150 bytes of template expand to 1 MB.
	small := `{{$a := printf "%01000d" 0}}{{$b := print $a $a $a $a $a $a $a $a $a $a}}{{print $b $b $b $b $b $b $b $b $b $b}}`
	var buf bytes.Buffer
	if err := template.Must(template.New("x").Parse(small)).Execute(&buf, nil); err != nil || buf.Len() < 1e5 {
		t.Fatalf("the scaled-down payload expanded to %d bytes, %v", buf.Len(), err)
	}
}

func TestTemplateAcceptsCommonAnnotations(t *testing.T) {
	for _, text := range []string{
		`{{ $value | humanize }}`,
		`{{ printf "%.2f" $value }}`,
		`{{ $labels.namespace }}`,
		`{{ if gt $value 1.0 }}high{{ end }}`,
		`{{ if gt $value 1.0 }}high{{ else if gt $value 0.5 }}medium{{ else }}low{{ end }}`,
		`{{ with $labels.job }}{{ . | toUpper }}{{ else }}unknown{{ end }}`,
		`{{ .Labels.instance }} is down; see {{ $externalURL }}`,
		`{{ $value | humanizePercentage }} of {{ $labels.job }} in {{ $externalLabels.cluster }}`,
		`{{ reReplaceAll "^(.*):[0-9]+$" "$1" $labels.instance }}`,
		`{{ printf "%5.1f%%" $value }}`,
		`{{/* a comment */}}plain text`,
		`{{ index $labels "pod" }} and {{ len $labels }}`,
		`{{ with humanize $value }}{{ . }}{{ end }}`,
		`{{ with $labels.pod | toUpper }}{{ . }}{{ end }}`,
		`{{ if match "^api" $labels.job }}api{{ end }}`,
		`{{ if ne $labels.job "batch" }}x{{ end }}`,
	} {
		if vs := secCheck(t, func(r *Rule) { r.Annotations["description"] = text }); len(vs) != 0 {
			t.Errorf("annotation %q: Check = %v, want no violations", text, vs)
		}
	}
}

func TestCheckFormat(t *testing.T) {
	for f, want := range map[string]string{
		"%.2f":            "",
		"%5.1f%%":         "",
		"%-8s|%8s":        "",
		"%.9e":            "",
		"%.10f":           "float precision is limited to one digit",
		"%.12g":           "float precision is limited to one digit",
		"%.10s":           "",
		"%99s":            "the widths and precisions of one format add up to 99; the limit is 16",
		"%9s%9s":          "add up to 18; the limit is 16",
		"%8.8s%1d":        "add up to 17; the limit is 16",
		"%100s":           "printf widths and precisions are limited to two digits",
		"%*d":             "must be written as numbers",
		"%[2]s":           "must be written as numbers",
		"%.F %.E %.G %.e": "",
	} {
		err := checkFormat(f)
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("checkFormat(%q) = %v, want %q", f, err, want)
		}
	}
}
