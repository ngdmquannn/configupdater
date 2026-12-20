package alertrules

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// maxExpanded is the most an annotation that passes checkTemplate may
// expand to, with label values of 1 KiB.
const maxExpanded = 64 << 10

// gen builds random annotation templates from the grammar checkTemplate
// allows, and from a few things it rejects.
type gen struct{ r *rand.Rand }

func (g *gen) pick(xs ...string) string { return xs[g.r.IntN(len(xs))] }

func (g *gen) operand() string {
	return g.pick("$value", ".Value", "$labels.l3", ".Labels.l7", "$externalLabels.e1", "$externalURL", ".ExternalURL",
		"$labels", ".Labels", "$", ".", ".", `"x<\"é"`, "1.5", "1e308", "true", `"5m"`, `"host:9090"`,
		"1e308+1e308i", "0x1F", "0o17", "1234567890123456", "123456789012.125", "-7", `"\xe2\x80"`, `"\xae"`)
}

func (g *gen) format() string {
	var b strings.Builder
	for range 1 + g.r.IntN(4) {
		if g.r.IntN(3) == 0 {
			b.WriteString(g.pick("a", "<é> ", "%%"))
			continue
		}
		b.WriteString("%")
		for _, flag := range "#+- 0" {
			if g.r.IntN(3) == 0 {
				b.WriteRune(flag)
			}
		}
		if g.r.IntN(2) == 0 {
			b.WriteString(strconv.Itoa(g.r.IntN(20)))
		}
		if g.r.IntN(2) == 0 {
			b.WriteString("." + strconv.Itoa(g.r.IntN(12)))
		}
		b.WriteString(g.pick("s", "v", "d", "q", "x", "X", "f", "F", "e", "E", "g", "G", "c", "U"))
	}
	return b.String()
}

// call returns a function call; piped leaves out the argument the pipe
// supplies.
func (g *gen) call(piped bool) string {
	args := func(n int) string {
		var parts []string
		for range n {
			parts = append(parts, g.operand())
		}
		return strings.Join(parts, " ")
	}
	last := func() string {
		if piped {
			return ""
		}
		return " " + g.operand()
	}
	switch fn := g.pick("printf", "printf", "reReplaceAll", "index", "len", "slice", "and", "or", "not", "eq", "gt",
		"humanize", "humanize1024", "humanizeDuration", "humanizePercentage", "humanizeTimestamp", "toTime", "title",
		"toUpper", "toLower", "match", "safeHtml", "pathPrefix", "externalURL", "graphLink", "tableLink", "parseDuration",
		"stripPort", "stripDomain", "now", "html", "js", "urlquery", "print", "args"); fn {
	case "printf":
		return "printf " + strconv.Quote(g.format()) + " " + args(g.r.IntN(3))
	case "reReplaceAll":
		return "reReplaceAll " + strconv.Quote(g.pick(".", "x*", "(a+)", "^(.*):[0-9]+$", "[<>]", "é", "(.)")) + " " +
			strconv.Quote(g.pick("$1", "", "0123456789abcdef", "$1$1", "<<<<", "x$1y")) + last()
	case "index":
		return "index " + g.pick("$labels", "$externalLabels", ".Labels") + " " + strconv.Quote("l"+strconv.Itoa(g.r.IntN(16))) + last()
	case "now", "pathPrefix", "externalURL":
		return fn
	default:
		return fn + " " + args(g.r.IntN(2)) + last()
	}
}

func (g *gen) pipe() string {
	s := g.operand()
	if g.r.IntN(2) == 0 {
		s = g.call(false)
	}
	for range g.r.IntN(3) {
		s += " | " + g.call(true)
	}
	return s
}

func (g *gen) body(depth int) string {
	var b strings.Builder
	for range 1 + g.r.IntN(4) {
		switch k := g.r.IntN(10); {
		case k < 2:
			b.WriteString(g.pick("text ", "<é>\\ ", "a"))
		case k < 5:
			b.WriteString("{{ " + g.pipe() + " }}")
		case k < 6:
			// Many copies of one action: linear growth must stay bounded too.
			b.WriteString(strings.Repeat("{{ "+g.pipe()+" }}", 1+g.r.IntN(60)))
		case depth < 4:
			kw := g.pick("if", "with")
			b.WriteString("{{ " + kw + " " + g.pipe() + " }}" + g.body(depth+1))
			if g.r.IntN(2) == 0 {
				b.WriteString("{{ else }}" + g.body(depth+1))
			}
			b.WriteString("{{ end }}")
		}
	}
	return b.String()
}

// checkExpansion fails t when text passes checkTemplate but expands past
// maxExpanded for one of the worst-case values.
func checkExpansion(t *testing.T, text string) bool {
	t.Helper()
	if len(text) > maxValue || checkTemplate(text) != nil {
		return false
	}
	for _, unit := range hostileUnits {
		for _, v := range []float64{1e308, -1e-308} {
			if n, _ := expandedSize(text, worstData(v, unit), maxExpanded); n > maxExpanded {
				t.Errorf("checkTemplate accepted %q, which expands past %d bytes with labels of %q and $value %g", text, maxExpanded, unit, v)
			}
		}
	}
	return true
}

func TestTemplateExpansionIsBounded(t *testing.T) {
	g := &gen{rand.New(rand.NewPCG(1, 2))}
	passed := 0
	for range 4000 {
		if checkExpansion(t, g.body(0)) {
			passed++
		}
		if t.Failed() {
			return
		}
	}
	if passed < 400 {
		t.Errorf("only %d of 4000 generated templates passed the check; the generator needs adjusting", passed)
	}
	t.Logf("%d of 4000 generated templates passed and expanded within %d bytes", passed, maxExpanded)
}

func FuzzTemplateExpansion(f *testing.F) {
	for _, seed := range []string{
		`{{ $value | humanize }} in {{ $labels.l1 }}`,
		`{{ with $labels.l1 | toUpper }}{{ . }}{{ . }}{{ end }}`,
		`{{ printf "%5.1f%%" $value }}`,
		`{{ reReplaceAll "^(.*):[0-9]+$" "$1" $labels.l2 | js }}`,
		strings.Repeat(`{{ $labels.l3 | js }}`, 40),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) { checkExpansion(t, text) })
}
