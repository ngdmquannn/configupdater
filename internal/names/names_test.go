package names

import (
	"strings"
	"testing"
)

func TestLabel(t *testing.T) {
	for _, ok := range []string{"a", "api-v2", "prod-eu", strings.Repeat("a", 63)} {
		if Label("x", ok) != nil {
			t.Errorf("Label(%q) rejected", ok)
		}
	}
	for _, bad := range []string{"", "API", "a.b", "-a", "a-", "a/b", "dev\npatches", strings.Repeat("a", 64)} {
		if Label("x", bad) == nil {
			t.Errorf("Label(%q) accepted", bad)
		}
	}
}

func TestSubdomain(t *testing.T) {
	for _, ok := range []string{"a", "shard-1", "my.app.v2"} {
		if Subdomain("x", ok) != nil {
			t.Errorf("Subdomain(%q) rejected", ok)
		}
	}
	for _, bad := range []string{"", "x/../../tmp", "a..b", ".a", "A", strings.Repeat("a", 254)} {
		if Subdomain("x", bad) == nil {
			t.Errorf("Subdomain(%q) accepted", bad)
		}
	}
}
