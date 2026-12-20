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
		`up{__name__ = "x"}`,
		"{__name__ # a comment\n=\"up\"}",
		`max_over_time(a[1h:1m]) / max_over_time(b[1h:1m])`,
		`quantile_over_time(0.9, a[1h:1m]) > 0 and max_over_time(b[1h:1m]) > 0`,
		`max_over_time(rate(x[5m])[1h:1m]) offset 1d`,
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
		`{__name__=~"up|x"}`:                    "__name__ matchers must be = with a string",
		`{job="a", __name__ !~ "x"}`:            "__name__ matchers must be = with a string",
		`{"__name__"=~"up"}`:                    "__name__ matchers must be = with a string",
		`{"\x5f_name__"=~"up"}`:                 "quoted label names must not contain escape sequences",
		`up[8d]`:                                "range [8d] is longer than spec.alerts.maxRange 7d",
		`max_over_time(up[30d:5m])`:             "range [30d:5m] is longer than spec.alerts.maxRange 7d",
		`max_over_time(up[1h:])`:                "subquery [1h:] needs a resolution of at least 1m",
		`max_over_time(up[1h:10s])`:             "subquery [1h:10s] needs a resolution of at least 1m",
		`up[5m+1m]`:                             "range [5m+1m] must be a duration such as [5m] or [1h:1m]",
		`up{__name__!="x"}`:                     "__name__ matchers must be = with a string",
		`up{__name__=foo}`:                      "__name__ matchers must be = with a string",
		"count({__name__ # x\n=~\".+\"}) > 0":   "__name__ matchers must be = with a string",
		"{__name__ # =\n!~ \"x\"}":              "__name__ matchers must be = with a string",
		`max_over_time(max_over_time(rate(x[5m])[1h:1m])[1h:1m])`:                           "nested subqueries are not allowed",
		`max_over_time(max_over_time(max_over_time(rate(x[7d])[7d:1m])[7d:1m])[7d:1m]) > 0`: "nested subqueries are not allowed",
		`max_over_time((max_over_time(a[1h:1m]) > 0)[1h:1m])`:                               "nested subqueries are not allowed",
		`max_over_time((max_over_time(a[1h:1m]) offset 1d)[1h:1m])`:                         "nested subqueries are not allowed",
		`max_over_time((max_over_time(a[1h:1m]) offset -1d)[1h:1m])`:                        "nested subqueries are not allowed",
		`max_over_time((max_over_time(a[1h:1m]) @ -100)[1h:1m])`:                            "nested subqueries are not allowed",
		"max_over_time((max_over_time(a[1h:1m]) offset # c\n-1d)[1h:1m])":                   "nested subqueries are not allowed",
		`max_over_time(max_over_time(a[1h:1m]) offset -1d [1h:1m])`:                         "nested subqueries are not allowed",
		"max_over_time(max_over_time(a[1h:1m]) offset # c\n -1d [1h:1m])":                   "nested subqueries are not allowed",
		`max_over_time(max_over_time(a[1h:1m]) @ +100 [1h:1m])`:                             "nested subqueries are not allowed",
		`up[]`: "range [] must be a duration such as [5m] or [1h:1m]",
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

// The review's cases, through Check.
func TestCheckRejectsMatcherAndSubqueryBypasses(t *testing.T) {
	for _, e := range []string{
		"count({__name__ # x\n=~\".+\"}) > 0",
		`count({__name__!=""}) > 0`,
		`max_over_time(max_over_time(max_over_time(rate(http_requests_total[7d])[7d:1m])[7d:1m])[7d:1m]) > 0`,
	} {
		if vs := secCheck(t, func(r *Rule) { r.Expr = e }); len(vs) == 0 {
			t.Errorf("Check accepted %q", e)
		}
	}
}
