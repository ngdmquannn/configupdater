// Package names checks Kubernetes object names. Names end up in file paths,
// patch targets, YAML comments and logs, so only these forms are accepted.
package names

import (
	"fmt"
	"regexp"
)

var (
	labelRE     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	subdomainRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
)

// Label checks a DNS-1123 label: lowercase letters, digits and "-", at most
// 63 characters. Container and environment names use it.
func Label(what, name string) error {
	if !labelRE.MatchString(name) {
		return fmt.Errorf("%s name %q must be a DNS-1123 label: lowercase letters, digits and \"-\", at most 63 characters", what, name)
	}
	return nil
}

// Subdomain checks a DNS-1123 subdomain, the format of most object names:
// labels joined by dots, at most 253 characters.
func Subdomain(what, name string) error {
	if len(name) > 253 || !subdomainRE.MatchString(name) {
		return fmt.Errorf("%s name %q must be a DNS-1123 subdomain: lowercase letters, digits, \"-\" and \".\"", what, name)
	}
	return nil
}
