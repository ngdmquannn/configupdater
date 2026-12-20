#!/bin/sh
# Tests of hack/check-exceptions.py: each case writes a throwaway root with
# a .trivyignore.yaml, a .grype.yaml and a source file, and expects the
# check to pass (0), fail (1) or stop on a file it can't read (2). The date
# is fixed with --today. hack/verify.sh exceptions runs it.
#
#   test/check-exceptions/run.sh
set -u
export LC_ALL=C
root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
failed=0 n=0

good_trivy='vulnerabilities:
  - id: CVE-2026-1
    purls: ["pkg:apk/alpine/busybox"]
    statement: a reason
    expired_at: 2027-01-31
misconfigurations:
  - id: KSV-0014
    paths: [deploy.yaml]
    statement: a reason
    expired_at: 2027-01-31'
good_grype='fail-on-severity: high
ignore:
  # Mirrors CVE-2026-1 in .trivyignore.yaml.
  # expires: 2027-01-31
  - vulnerability: CVE-2026-1
    package:
      name: busybox
    reason: a reason
  - vulnerability: CVE-2026-2 # expires: 2027-01-31
    reason: a reason'
good_src='x := path.Join(a, b) // nosemgrep: use-filepath-join -- slash paths in an in-memory file system'

# check WANT NAME TRIVY GRYPE SRC [TODAY]: write the three files under a
# fresh root and expect exit status WANT. An empty TRIVY or GRYPE leaves
# that file out. It runs in this shell, so failed and n keep their values.
check() {
  want=$1 name=$2 n=$((n + 1))
  rm -rf "$t/r" && mkdir -p "$t/r/src"
  [ -z "$3" ] || printf '%s\n' "$3" >"$t/r/.trivyignore.yaml"
  [ -z "$4" ] || printf '%s\n' "$4" >"$t/r/.grype.yaml"
  printf '%s\n' "$5" >"$t/r/src/main.go"
  rc=0
  python3 -I "$root/hack/check-exceptions.py" --today "${6:-2026-12-20}" "$t/r" >"$t/out" 2>&1 || rc=$?
  if [ "$rc" != "$want" ]; then
    echo "FAIL $name: exit $rc, want $want" >&2
    sed 's/^/  /' "$t/out" >&2
    failed=1
  fi
}

check 0 "valid exceptions" "$good_trivy" "$good_grype" "$good_src"
check 0 "the last day before expiry" "$good_trivy" "$good_grype" "$good_src" 2027-01-31
check 1 "a passed expiry" "$good_trivy" "$good_grype" "$good_src" 2027-02-01
check 0 "no exceptions at all" "misconfigurations: []" "fail-on-severity: high" "x := 1"
check 0 "the repository as it is" "$(cat "$root/.trivyignore.yaml")" "$(cat "$root/.grype.yaml")" "$good_src"

check 1 "a Trivy entry without expired_at" "misconfigurations:
  - id: KSV-0014
    statement: a reason" "$good_grype" "$good_src"
check 1 "a Trivy entry without a statement" "misconfigurations:
  - id: KSV-0014
    expired_at: 2027-01-31" "$good_grype" "$good_src"
check 1 "a Trivy vulnerability without purls" "vulnerabilities:
  - id: CVE-2026-1
    statement: a reason
    expired_at: 2027-01-31" "$good_grype" "$good_src"
check 1 "a Trivy expiry that isn't a date" "misconfigurations:
  - id: KSV-0014
    statement: a reason
    expired_at: soon" "$good_grype" "$good_src"

check 1 "a Grype entry without an expiry" "$good_trivy" "ignore:
  - vulnerability: CVE-2026-1
    reason: a reason" "$good_src"
check 1 "a Grype expiry above a blank line" "$good_trivy" "ignore:
  # expires: 2027-01-31

  - vulnerability: CVE-2026-1
    reason: a reason" "$good_src"
check 1 "a Grype entry without a reason" "$good_trivy" "ignore:
  - vulnerability: CVE-2026-1 # expires: 2027-01-31" "$good_src"
check 1 "a passed Grype expiry" "$good_trivy" "ignore:
  - vulnerability: CVE-2026-1 # expires: 2026-12-19
    reason: a reason" "$good_src"
check 1 "a Grype expiry that isn't a date" "$good_trivy" "ignore:
  - vulnerability: CVE-2026-1 # expires: 2027-02-30
    reason: a reason" "$good_src"

check 1 "nosemgrep without a rule" "$good_trivy" "$good_grype" 'x := 1 // nosemgrep'
check 1 "nosemgrep without a reason" "$good_trivy" "$good_grype" 'x := 1 // nosemgrep: use-filepath-join'
check 1 "nosemgrep with an empty reason" "$good_trivy" "$good_grype" 'x := 1 // nosemgrep: use-filepath-join -- '
check 1 "noopengrep" "$good_trivy" "$good_grype" 'x := 1 // noopengrep: use-filepath-join -- a reason'
check 1 "nosem" "$good_trivy" "$good_grype" 'x := 1 // nosem: use-filepath-join -- a reason'
check 0 "a word that contains nosem" "$good_trivy" "$good_grype" 'nosemicolon := 1'

check 2 "a .trivyignore.yaml that doesn't parse" "vulnerabilities: [" "$good_grype" "$good_src"
check 2 "a .grype.yaml that doesn't parse" "$good_trivy" "ignore: [" "$good_src"

[ "$failed" = 0 ] && echo "ok: $n check-exceptions tests"
exit "$failed"
