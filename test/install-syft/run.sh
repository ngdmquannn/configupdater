#!/bin/sh
# Fast tests of hack/install-syft.sh with no network: a stub curl serves the
# archive. The Release workflow failed on v0.1.0 because the archive landed in
# the checkout and goreleaser refused the dirty tree, so every test runs the
# script from an empty directory and checks that it stays empty.
# hack/verify.sh scripts runs it.
#
#   test/install-syft/run.sh
set -u
export LC_ALL=C
root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
script=$root/hack/install-syft.sh
t=$(mktemp -d) || exit 1
trap 'rm -rf "$t"' EXIT
failed=0 n=0

# A missing tool would make the script fail for the wrong reason, so stop.
for tool in sha256sum tar; do
  command -v "$tool" >/dev/null || { echo "test/install-syft: $tool not installed"; exit 1; }
done
# PATH holds only these tools and the stubs, so nothing reaches the network.
mkdir "$t/bin" "$t/stub" || exit 1
for tool in sh tar gzip mkdir mktemp rm cat sha256sum; do
  if command -v "$tool" >/dev/null; then ln -s "$(command -v "$tool")" "$t/bin/$tool"; fi
done
# The stub curl logs its arguments and writes $STUB_ARCHIVE where the real
# one would: to the path after -o, or with -O to the working directory.
cat >"$t/bin/curl" <<'EOF'
#!/bin/sh
echo "curl $*" >>"$STUB_LOG"
remote="" url=""
while [ $# -gt 0 ]; do
  case $1 in
    -o) cat "$STUB_ARCHIVE" >"$2"; shift ;;
    --retry | --proto) shift ;;
    --*) ;;
    -*O*) remote=1 ;;
    *://*) url=$1 ;;
  esac
  shift
done
if [ -n "$remote" ]; then cat "$STUB_ARCHIVE" >"${url##*/}"; fi
EOF
# The stub sha256sum accepts any archive and logs the line it checked, so
# the success path can run without the real syft archive.
cat >"$t/stub/sha256sum" <<'EOF'
#!/bin/sh
cat >>"$STUB_LOG"
EOF
chmod +x "$t/bin/curl" "$t/stub/sha256sum"

mkdir "$t/src" && printf '#!/bin/sh\necho syft\n' >"$t/src/syft"
chmod +x "$t/src/syft"
tar -czf "$t/good.tar.gz" -C "$t/src" syft
echo 'not an archive' >"$t/junk.tar.gz"
sha=$(sed -n 's/^SYFT_SHA256=//p' "$script")
version=$(sed -n 's/^SYFT_VERSION=//p' "$script")

# run PATH_PREFIX ARCHIVE ARGS... runs the script from the empty $work.
run() {
  n=$((n + 1)) work=$t/work-$n dest=$t/dest-$n tmp=$t/tmp-$n
  mkdir "$work" "$tmp"
  export STUB_LOG="$t/log-$n" STUB_ARCHIVE="$2"
  : >"$STUB_LOG"
  p=$1; shift 2
  out=$(cd "$work" && PATH="$p$t/bin" TMPDIR="$tmp" sh "$script" "$@" 2>&1)
  rc=$?
}
bad() { echo "FAIL $name: $*"; printf '%s\n' "$out" | sed 's/^/    /'; failed=1; }
empty() { [ -z "$(ls -A "$1")" ] || bad "$2 is not empty: $(ls -A "$1")"; }

name="installs syft into DEST and leaves the working directory clean"
run "$t/stub:" "$t/good.tar.gz" "$t/dest-1"
[ "$rc" = 0 ] || bad "exit status $rc, want 0"
[ -x "$dest/syft" ] || bad "no syft in DEST"
empty "$work" "the working directory"
empty "$tmp" "TMPDIR"
grep -qx "$sha  syft_${version}_linux_amd64.tar.gz" "$STUB_LOG" || bad "sha256sum didn't check the pinned SHA-256"
grep -q "https://github.com/anchore/syft/releases/download/v${version}/syft_${version}_linux_amd64.tar.gz" "$STUB_LOG" ||
  bad "curl didn't fetch the pinned release"
for flag in "--proto =https" --tlsv1.2 "--retry 3"; do
  grep -q -- "^curl .*$flag" "$STUB_LOG" || bad "curl ran without $flag"
done

name="rejects an archive with the wrong SHA-256"
run "" "$t/junk.tar.gz" "$t/dest-2"
# Exit status 1 and FAILED come from sha256sum -c; a missing tool or a
# broken stub fails differently.
[ "$rc" = 1 ] || bad "exit status $rc, want 1"
case $out in *FAILED*) ;; *) bad "output lacks sha256sum's FAILED" ;; esac
[ ! -e "$dest/syft" ] || bad "syft installed from a bad archive"
empty "$work" "the working directory"
empty "$tmp" "TMPDIR"

name="needs DEST"
run "" "$t/good.tar.gz"
[ "$rc" = 2 ] || bad "exit status $rc, want 2"

[ "$failed" = 0 ] && echo "ok $n tests"
exit "$failed"
