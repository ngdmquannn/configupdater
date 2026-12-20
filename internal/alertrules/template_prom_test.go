package alertrules

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"text/template"
	"time"
	"unicode"

	"github.com/ngdmquannn/configupdater/api/v1alpha1"
)

// This file mimics how Prometheus expands an annotation: its template
// data and the template functions an annotation may call. The functions
// follow Prometheus's template/template.go closely enough to produce
// outputs of the same size.

// alertData is the data Prometheus passes to an annotation template.
type alertData struct {
	Labels         map[string]string
	ExternalLabels map[string]string
	ExternalURL    string
	Value          any
}

// hostileUnits are what label values repeat: each makes some function
// expand the most. js writes \u003C for <, html &#34; for ", %q \x01 for
// a control character, toUpper 3 bytes for the 2 of U+0250 and 6 for the
// 2 of U+0390, and title, which changes the first letter of each word, 6
// for U+0390 after a space.
var hostileUnits = []string{"<\"'&\\\x01é\u0250\u2028\u0085😀a", "<", "\"", "\x01", "\x00", "\u0250", "\u2028", "\u0390", "\u0390 "}

// hostile repeats unit to n bytes.
func hostile(unit string, n int) string {
	var b strings.Builder
	for b.Len() < n {
		for _, r := range unit {
			if b.Len()+len(string(r)) > n {
				return b.String() + strings.Repeat("a", n-b.Len())
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// worstData has 16 labels of 1 KiB made of unit, as many external labels
// and a 1 KiB external URL, with value as the sample value.
func worstData(value float64, unit string) alertData {
	d := alertData{Labels: map[string]string{}, ExternalLabels: map[string]string{}, ExternalURL: "https://" + hostile(unit, 1<<10-8), Value: value}
	for i := range 16 {
		d.Labels[fmt.Sprintf("l%d", i)] = hostile(unit, 1<<10)
		d.ExternalLabels[fmt.Sprintf("e%d", i)] = hostile(unit, 1<<10)
	}
	return d
}

func toFloat(v any) (float64, error) {
	switch v := v.(type) {
	case float64:
		return v, nil
	case int:
		return float64(v), nil
	case string:
		return strconv.ParseFloat(v, 64)
	}
	return 0, fmt.Errorf("can't convert %T to a float", v)
}

func humanizeWith(base float64, big, small []string) func(any) (string, error) {
	return func(v any) (string, error) {
		f, err := toFloat(v)
		if err != nil {
			return "", err
		}
		if f == 0 || math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Sprintf("%.4g", f), nil
		}
		prefix := ""
		if math.Abs(f) >= 1 {
			for _, p := range big {
				if math.Abs(f) < base {
					break
				}
				prefix, f = p, f/base
			}
		} else {
			for _, p := range small {
				if math.Abs(f) >= 1 {
					break
				}
				prefix, f = p, f*base
			}
		}
		return fmt.Sprintf("%.4g%s", f, prefix), nil
	}
}

func humanizeDuration(v any) (string, error) {
	f, err := toFloat(v)
	if err != nil {
		return "", err
	}
	if math.Abs(f) < 1 {
		return fmt.Sprintf("%.4gms", f*1000), nil
	}
	s := int64(f)
	return fmt.Sprintf("%dd %dh %dm %ds", s/86400, s/3600%24, s/60%60, s%60), nil
}

func toTime(v any) (*time.Time, error) {
	f, err := toFloat(v)
	if err != nil {
		return nil, err
	}
	t := time.Unix(int64(f), 0).UTC()
	return &t, nil
}

// promFuncs are Prometheus's template functions that templateFuncs allows;
// text/template provides the builtins.
func promFuncs(d alertData) template.FuncMap {
	link := func(tab string) func(string) string {
		return func(expr string) string {
			return d.ExternalURL + "/graph?g0.expr=" + url.QueryEscape(expr) + "&g0.tab=" + tab
		}
	}
	return template.FuncMap{
		"humanize":           humanizeWith(1000, []string{"k", "M", "G", "T", "P", "E", "Z", "Y"}, []string{"m", "u", "n", "p", "f", "a", "z", "y"}),
		"humanize1024":       humanizeWith(1024, []string{"ki", "Mi", "Gi", "Ti", "Pi", "Ei", "Zi", "Yi"}, nil),
		"humanizeDuration":   humanizeDuration,
		"humanizePercentage": func(v any) (string, error) { f, err := toFloat(v); return fmt.Sprintf("%.4g%%", f*100), err },
		"humanizeTimestamp": func(v any) (string, error) {
			t, err := toTime(v)
			if err != nil {
				return "", err
			}
			return t.String(), nil
		},
		"toTime":  toTime,
		"title":   title,
		"toUpper": func(s string) string { return mapRunes(s, specialUpper, unicode.ToUpper) },
		"toLower": func(s string) string { return mapRunes(s, specialLower, unicode.ToLower) },
		"match":   regexp.MatchString,
		"reReplaceAll": func(pattern, repl, text string) string {
			return regexp.MustCompile(pattern).ReplaceAllString(text, repl)
		},
		"safeHtml":      func(s string) string { return s },
		"pathPrefix":    func() string { return "/" + strings.Repeat("p", 1<<10-1) },
		"externalURL":   func() string { return d.ExternalURL },
		"graphLink":     link("0"),
		"tableLink":     link("1"),
		"parseDuration": func(s string) (float64, error) { dur, err := v1alpha1.ParseDuration(s); return dur.Seconds(), err },
		"stripPort": func(s string) string {
			if host, _, err := net.SplitHostPort(s); err == nil {
				return host
			}
			return s
		},
		"stripDomain": func(s string) string {
			if net.ParseIP(s) != nil {
				return s
			}
			host, _, _ := strings.Cut(s, ".")
			return host
		},
		"now": func() float64 { return float64(time.Now().Unix()) },
	}
}

// errTooLong stops a template whose output passed the limit.
var errTooLong = errors.New("output too long")

// limitWriter fails once more than limit bytes are written.
type limitWriter struct{ n, limit int }

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.n += len(p); w.n > w.limit {
		return 0, errTooLong
	}
	return len(p), nil
}

// expandedSize runs text as Prometheus would with d and returns how many
// bytes it writes, up to just past limit.
func expandedSize(text string, d alertData, limit int) (int, error) {
	tm, err := template.New("annotation").Funcs(promFuncs(d)).Parse(templateDefs + text)
	if err != nil {
		return 0, err
	}
	w := &limitWriter{limit: limit}
	err = tm.Execute(w, d)
	if w.n > limit || errors.Is(err, errTooLong) {
		return w.n, nil
	}
	return w.n, err
}

// The worst-case data must make the escaping functions expand, or the
// bound below proves nothing.
func TestWorstDataExpands(t *testing.T) {
	for _, u := range hostileUnits {
		if n := len(worstData(0, u).Labels["l0"]); n != 1<<10 {
			t.Errorf("a label made of %q is %d bytes, want 1 KiB", u, n)
		}
	}
	for _, c := range []struct {
		text, unit string
		least      int
	}{
		{`{{ $labels.l0 }}`, "a", 1 << 10},
		{`{{ $labels.l0 | js }}`, "<", 6 << 10},
		{`{{ $labels.l0 | html }}`, "\"", 5 << 10},
		{`{{ $labels.l0 | urlquery }}`, "<", 3 << 10},
		{`{{ printf "%q" $labels.l0 }}`, "\x01", 4 << 10},
		{`{{ $labels.l0 | toUpper }}`, "\u0250", 3 << 9},
		{`{{ printf "%f" $value }}`, "a", 309},
	} {
		if n, err := expandedSize(c.text, worstData(1e308, c.unit), 1<<20); err != nil || n < c.least {
			t.Errorf("%s with %q expands to %d bytes (%v), want at least %d", c.text, c.unit, n, err, c.least)
		}
	}
}

// Prometheus cases strings with golang.org/x/text/cases, which applies the
// full special casing of Unicode: some runes map to several. These are the
// ones that grow the most; mapRunes uses them before the simple mapping.
var (
	specialUpper = map[rune]string{'ß': "SS", 'ŉ': "ʼN", 'ΐ': "\u0399\u0308\u0301", 'ΰ': "\u03a5\u0308\u0301",
		'և': "ԵՒ", 'ﬀ': "FF", 'ᾳ': "ΑΙ", 'ῒ': "\u0399\u0308\u0300"}
	specialLower = map[rune]string{'İ': "i\u0307"}
)

func mapRunes(s string, special map[rune]string, simple func(rune) rune) string {
	var b strings.Builder
	for _, r := range s {
		if m, ok := special[r]; ok {
			b.WriteString(m)
		} else {
			b.WriteRune(simple(r))
		}
	}
	return b.String()
}

// title upper-cases the first letter of each word and leaves the rest, as
// cases.Title with cases.NoLower does.
func title(s string) string {
	var b strings.Builder
	start := true
	for _, r := range s {
		switch {
		case start && unicode.IsLetter(r):
			b.WriteString(mapRunes(string(r), specialUpper, unicode.ToTitle))
			start = false
		default:
			b.WriteRune(r)
			start = unicode.IsSpace(r)
		}
	}
	return b.String()
}
