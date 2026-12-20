package alertrules

import (
	"strings"
	"testing"
)

const week = "7d"

func TestCheckExprAccepts(t *testing.T) {
	for _, expr := range []string{
		`up == 0`,
		`sum by (namespace) (rate(http_requests_total{job="api", code=~"5.."}[5m])) > 1`,
		`max_over_time((rate(x[5m]))[1h:1m])`,
		`count({__name__="up", job="a"})`,
		`up{path=")"} or up{path='(]'} or up{path="\")"} or label_replace(up, "a", "$1", "b", "(.*)")`,
		"up{path=`)}`}",
		"up{path=`a\n)`} == 1",
		"up # a comment with ) and [ and {\n== 0",
		"(\n  up\n)\n# trailing comment )",
		`{"__name__"="up"}`,
		`up[7d]`,
		`up[ 1h : 5m ]`,
		`up{__name__!="x"}`,
	} {
		if err := checkExpr(expr, week); err != nil {
			t.Errorf("checkExpr(%q) = %v, want nil", expr, err)
		}
	}
}

func TestCheckExprRejects(t *testing.T) {
	for expr, want := range map[string]string{
		`up{namespace="x"} == 0) or (vector(0)`: "expr has unbalanced parentheses",
		`(up`:                                   "expr has unbalanced parentheses",
		`up)`:                                   "expr has unbalanced parentheses",
		`(up]`:                                  "expr has unbalanced brackets",
		`up{a="b"`:                              "expr has unbalanced braces",
		`up}`:                                   "expr has unbalanced braces",
		`rate(up[5m)]`:                          "expr has unbalanced parentheses",
		`up{a="b}`:                              "expr has an unterminated string",
		`up{a='b}`:                              "expr has an unterminated string",
		"up{a=`b}":                              "expr has an unterminated string",
		`up{a="b\"}`:                            "expr has an unterminated string",
		`{__name__=~"up|x"}`:                    "__name__ regex matchers are not allowed",
		`{job="a", __name__ !~ "x"}`:            "__name__ regex matchers are not allowed",
		`{"__name__"=~"up"}`:                    "__name__ regex matchers are not allowed",
		`{"\x5f_name__"=~"up"}`:                 "quoted label names must not contain escape sequences",
		`up[8d]`:                                "range [8d] is longer than spec.alerts.maxRange 7d",
		`max_over_time(up[30d:5m])`:             "range [30d:5m] is longer than spec.alerts.maxRange 7d",
		`max_over_time(up[1h:])`:                "subquery [1h:] needs a resolution of at least 1m",
		`max_over_time(up[1h:10s])`:             "subquery [1h:10s] needs a resolution of at least 1m",
		`up[5m+1m]`:                             "range [5m+1m] must be a duration such as [5m] or [1h:1m]",
		`up[]`:                                  "range [] must be a duration such as [5m] or [1h:1m]",
		// Prometheus ends a comment at \r too, so the ) after it is live.
		"up # x\r) or (vector(0)": "expr has unbalanced parentheses",
		// Prometheus ends a quoted string at a newline.
		"up{a=\"b\n)\"}":   "expr has an unterminated string",
		"up{a='b\n)'}":     "expr has an unterminated string",
		"up{a=\"b\\\n)\"}": "expr has an unterminated string",
	} {
		err := checkExpr(expr, week)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("checkExpr(%q) = %v, want %q", expr, err, want)
		}
	}
}
