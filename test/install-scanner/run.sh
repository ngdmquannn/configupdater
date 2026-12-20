#!/bin/sh
# Fast tests of hack/install-scanner.sh with no network: a stub curl serves
# the download and a stub uname picks the platform. Like test/install-syft,
# every test runs the script from an empty directory and checks that it
# stays empty, because goreleaser refuses a dirty checkout.
# hack/verify.sh scripts runs it.
#
#   test/install-scanner/run.sh
set -u
export LC_ALL=C
root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
script=$root/hack/install-scanner.sh
t=$(mktemp -d) || exit 1
trap 'rm -rf "$t"' EXIT
failed=0 n=0

# A missing tool would make the script fail for the wrong reason, so stop.
for tool in sha256sum tar; do
  command -v "$tool" >/dev/null || { echo "test/install-scanner: $tool not installed"; exit 1; }
done
# PATH holds only these tools and the stubs, so nothing reaches the network.
mkdir "$t/bin" "$t/stub" || exit 1
for tool in sh tar gzip mkdir mktemp rm cat cp chmod sha256sum; do
  if command -v "$tool" >/dev/null; then ln -s "$(command -v "$tool")" "$t/bin/$tool"; fi
done
# The stub curl logs its arguments and writes $STUB_FILE to the path after -o.
cat >"$t/bin/curl" <<'EOF'
#!/bin/sh
echo "curl $*" >>"$STUB_LOG"
while [ $# -gt 0 ]; do
  case $1 in
    -o) cat "$STUB_FILE" >"$2"; shift ;;
  esac
  shift
done
EOF
# The stub uname reports $STUB_OS and $STUB_ARCH.
cat >"$t/bin/uname" <<'EOF'
#!/bin/sh
case $1 in -s) echo "$STUB_OS" ;; -m) echo "$STUB_ARCH" ;; *) exit 1 ;; esac
EOF
# The stub sha256sum accepts any file and logs the line it checked, so the
# success path can run without the real releases.
cat >"$t/stub/sha256sum" <<'EOF'
#!/bin/sh
cat >>"$STUB_LOG"
EOF
# The stub git logs its arguments and stands in for a fetch of the rules:
# checkout copies $STUB_TREE into the repository and rev-parse prints
# $STUB_COMMIT, the commit the "fetch" got.
cat >"$t/bin/git" <<'EOF'
#!/bin/sh
echo "git $*" >>"$STUB_LOG"
dir=.
while [ $# -gt 0 ]; do
  case $1 in
    -C) dir=$2; shift 2 ;;
    -c) shift 2 ;;
    *) break ;;
  esac
done
case $1 in
  init) for a; do last=$a; done; mkdir -p "$last" ;;
  fetch) ;;
  checkout) cp -R "$STUB_TREE/." "$dir/" ;;
  rev-parse) echo "$STUB_COMMIT" ;;
  *) exit 1 ;;
esac
EOF
chmod +x "$t/bin/curl" "$t/bin/uname" "$t/bin/git" "$t/stub/sha256sum"

pin() { sed -n "s/^$1=//p" "$script"; }
commit=$(pin OPENGREP_RULES_COMMIT)

# Stand-ins for the releases: a tar.gz holding the binary for trivy and
# grype, the bare binary for opengrep, and a tree for the rules with one
# ruleset the script must copy and one it must leave out.
mkdir "$t/src" && printf '#!/bin/sh\necho scanner\n' >"$t/src/bin" && chmod +x "$t/src/bin"
for tool in trivy grype; do
  mkdir "$t/src/$tool" && cp "$t/src/bin" "$t/src/$tool/$tool"
  tar -czf "$t/$tool.tar.gz" -C "$t/src/$tool" "$tool"
done
cp "$t/src/bin" "$t/opengrep.bin"
export STUB_TREE="$t/src/rules"
for r in $(pin OPENGREP_RULESETS | tr -d '"') python; do
  mkdir -p "$STUB_TREE/$r/sub" && echo 'rules: []' >"$STUB_TREE/$r/sub/rule.yaml"
done
echo 'rules: []' >"$STUB_TREE/go/sub/rule.test.yaml"
echo 'not an archive' >"$t/junk"

# run PATH_PREFIX FILE OS ARCH ARGS... runs the script from the empty $work.
run() {
  n=$((n + 1)) work=$t/work-$n dest=$t/dest-$n tmp=$t/tmp-$n
  mkdir "$work" "$tmp"
  export STUB_LOG="$t/log-$n" STUB_FILE="$2" STUB_OS="$3" STUB_ARCH="$4"
  : >"$STUB_LOG"
  p=$1; shift 4
  out=$(cd "$work" && PATH="$p$t/bin" TMPDIR="$tmp" sh "$script" "$@" 2>&1)
  rc=$?
}
bad() { echo "FAIL $name: $*"; printf '%s\n' "$out" | sed 's/^/    /'; failed=1; }
empty() { [ -z "$(ls -A "$1")" ] || bad "$2 is not empty: $(ls -A "$1")"; }
# fetched SHA256 FILE URL checks the pinned download and the curl flags.
fetched() {
  grep -qx "$1  $2" "$STUB_LOG" || bad "sha256sum didn't check $1  $2"
  grep -q "^curl .* $3\$" "$STUB_LOG" || bad "curl didn't fetch $3"
  for flag in "--proto =https" --tlsv1.2 "--retry 3"; do
    grep -q -- "^curl .*$flag" "$STUB_LOG" || bad "curl ran without $flag"
  done
  empty "$work" "the working directory"
  empty "$tmp" "TMPDIR"
}

# installs TOOL DOWNLOAD OS ARCH SHA256_PIN FILE URL installs TOOL on OS/ARCH
# from the stub DOWNLOAD and checks the pinned download and the binary.
installs() {
  name="installs $1 on $3/$4"
  run "$t/stub:" "$2" "$3" "$4" "$1" "$t/dest-$((n + 1))"
  [ "$rc" = 0 ] || bad "exit status $rc, want 0"
  [ -x "$dest/$1" ] || bad "no executable $1 in DEST"
  fetched "$(pin "$5")" "$6" "$7/$6"
}

v=$(pin TRIVY_VERSION) u=https://github.com/aquasecurity/trivy/releases/download/v$(pin TRIVY_VERSION)
installs trivy "$t/trivy.tar.gz" Linux x86_64 TRIVY_SHA256_linux_amd64 "trivy_${v}_Linux-64bit.tar.gz" "$u"
installs trivy "$t/trivy.tar.gz" Darwin arm64 TRIVY_SHA256_darwin_arm64 "trivy_${v}_macOS-ARM64.tar.gz" "$u"
v=$(pin GRYPE_VERSION) u=https://github.com/anchore/grype/releases/download/v$(pin GRYPE_VERSION)
installs grype "$t/grype.tar.gz" Linux x86_64 GRYPE_SHA256_linux_amd64 "grype_${v}_linux_amd64.tar.gz" "$u"
installs grype "$t/grype.tar.gz" Darwin arm64 GRYPE_SHA256_darwin_arm64 "grype_${v}_darwin_arm64.tar.gz" "$u"
u=https://github.com/opengrep/opengrep/releases/download/v$(pin OPENGREP_VERSION)
installs opengrep "$t/opengrep.bin" Linux x86_64 OPENGREP_SHA256_linux_amd64 opengrep_linux_x86 "$u"
installs opengrep "$t/opengrep.bin" Darwin arm64 OPENGREP_SHA256_darwin_arm64 opengrep_osx_arm64 "$u"

name="installs the opengrep rulesets the workflows run, without the tests"
export STUB_COMMIT="$commit"
run "$t/stub:" "$t/junk" Linux x86_64 opengrep-rules "$t/dest-$((n + 1))"
[ "$rc" = 0 ] || bad "exit status $rc, want 0"
for r in $(pin OPENGREP_RULESETS | tr -d '"'); do
  [ -f "$dest/opengrep-rules/$r/sub/rule.yaml" ] || bad "no $r ruleset"
done
[ ! -e "$dest/opengrep-rules/go/sub/rule.test.yaml" ] || bad "copied a rule test"
[ ! -e "$dest/opengrep-rules/python" ] || bad "copied a ruleset the workflows don't run"
grep -q "^git -c protocol.allow=never -c protocol.https.allow=always .*fetch -q --depth 1 https://github.com/opengrep/opengrep-rules $commit\$" "$STUB_LOG" ||
  bad "git didn't fetch the pinned commit over HTTPS only"
! grep -q '^curl' "$STUB_LOG" || bad "downloaded with curl"
empty "$work" "the working directory"
empty "$tmp" "TMPDIR"

name="rejects rules from another commit"
export STUB_COMMIT=0000000000000000000000000000000000000000
run "$t/stub:" "$t/junk" Linux x86_64 opengrep-rules "$t/dest-$((n + 1))"
[ "$rc" = 1 ] || bad "exit status $rc, want 1"
case $out in *"got commit $STUB_COMMIT"*) ;; *) bad "output doesn't name the commit it got" ;; esac
[ ! -e "$dest/opengrep-rules" ] || bad "installed rules from another commit"
empty "$work" "the working directory"
empty "$tmp" "TMPDIR"

name="rejects a download with the wrong SHA-256"
run "" "$t/junk" Linux x86_64 trivy "$t/dest-$((n + 1))"
# Exit status 1 and FAILED come from sha256sum -c; a missing tool or a
# broken stub fails differently.
[ "$rc" = 1 ] || bad "exit status $rc, want 1"
case $out in *FAILED*) ;; *) bad "output lacks sha256sum's FAILED" ;; esac
[ ! -e "$dest/trivy" ] || bad "trivy installed from a bad download"
empty "$work" "the working directory"
empty "$tmp" "TMPDIR"

name="rejects an unsupported platform before any download"
run "$t/stub:" "$t/trivy.tar.gz" Linux s390x trivy "$t/dest-$((n + 1))"
[ "$rc" = 1 ] || bad "exit status $rc, want 1"
case $out in *"unsupported platform Linux/s390x"*) ;; *) bad "output doesn't name the platform" ;; esac
[ ! -s "$STUB_LOG" ] || bad "downloaded something: $(cat "$STUB_LOG")"

name="rejects an unknown tool"
run "$t/stub:" "$t/trivy.tar.gz" Linux x86_64 semgrep "$t/dest-$((n + 1))"
[ "$rc" = 2 ] || bad "exit status $rc, want 2"
[ ! -s "$STUB_LOG" ] || bad "downloaded something: $(cat "$STUB_LOG")"

name="needs TOOL and DEST"
run "" "$t/trivy.tar.gz" Linux x86_64 trivy
[ "$rc" = 2 ] || bad "exit status $rc, want 2"

[ "$failed" = 0 ] && echo "ok $n tests"
exit "$failed"
