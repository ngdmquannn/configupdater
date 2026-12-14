#!/bin/sh
# Fast tests of examples/ci/render-newest.sh and publish-oci.sh, with no
# cluster or registry: test/ci-scripts/oras stands in for oras, a stub
# configupdater records its calls, and throwaway Git repositories play the
# GitOps checkout. hack/verify.sh scripts runs it.
#
#   test/ci-scripts/run.sh
set -u
export LC_ALL=C
root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
failed=0 n=0

# PATH holds only these tools, so a missing configupdater is really missing.
mkdir "$t/bin" "$t/cu" "$t/home"
for tool in sh sed sort diff mktemp cp find rm mkdir mv cat ls git; do
  ln -s "$(command -v "$tool")" "$t/bin/$tool"
done
cp "$root/test/ci-scripts/oras" "$t/bin/oras"
cat >"$t/cu/configupdater" <<'EOF'
#!/bin/sh
echo "configupdater $*" >>"$STUB_REGISTRY/log"
case $1 in lint) exit "${STUB_LINT_RC:-0}" ;; esac
EOF
chmod +x "$t/cu/configupdater"
# A Git hook, such as pre-commit running hack/verify.sh, exports GIT_DIR and
# GIT_INDEX_FILE for the real repository. Drop every GIT_ variable so the
# throwaway repositories can't reach it, and stop Git from looking above $t.
for v in $(env | sed -n 's/^\(GIT_[A-Za-z0-9_]*\)=.*/\1/p'); do unset "$v"; done
export GIT_CEILING_DIRECTORIES="$t"
# Keep the developer's Git settings, such as commit signing, out of the tests.
export HOME="$t/home" GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.com \
  GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.com
cfg=registry.example.com/shop/api-config

# start NAME begins a test with an empty registry.
start() {
  n=$((n + 1)) name=$1
  export STUB_REGISTRY="$t/reg-$n"
  mkdir "$STUB_REGISTRY"
  : >"$STUB_REGISTRY/log"
}
bad() { echo "FAIL $name: $*"; printf '%s\n' "$out" | sed 's/^/    /'; failed=1; }
want_rc() { [ "$rc" = "$1" ] || bad "exit status $rc, want $1"; }
want_out() { case $out in *"$1"*) ;; *) bad "output lacks '$1'" ;; esac; }
# logged PREFIX: a call since the log was last cleared starts with PREFIX.
logged() {
  while read -r line; do case $line in "$1"*) return 0 ;; esac; done <"$STUB_REGISTRY/log"
  return 1
}
want_log() { logged "$1" || bad "no call '$1'"; }
no_log() { ! logged "$1" || bad "unexpected call '$1'"; }
oras() { PATH="$t/bin" "$t/bin/oras" "$@"; }
digest() { oras resolve "$1" 2>/dev/null; }

render() { out=$(PATH="$t/bin:$t/cu" sh "$root/examples/ci/render-newest.sh" "$cfg" "$@" 2>&1); rc=$?; }
# push_cfg TAG... pushes an AppConfig under each TAG.
push_cfg() {
  mkdir -p "$t/src" && echo 'kind: AppConfig' >"$t/src/app-config.yaml"
  for tag in "$@"; do (cd "$t/src" && oras push "$cfg:$tag" app-config.yaml:x >/dev/null); done
}

# render-newest.sh

start "render picks the highest seq as a number"
push_cfg dev-9-aaaaaaa dev-10-bbbbbbb dev-3-ccccccc dev-0011-fffffff1 devx-99-aaaaaaa dev-99-zz staging-50-aaaaaaa
render dev "$t/gitops" "$t/cu.yaml"
want_rc 0
want_out "TAG=dev-0011-fffffff1"
want_out "SEQ=11"
want_out "DIGEST=$(digest "$cfg:dev-0011-fffffff1")"
want_log "configupdater render --config $t/cu.yaml --gitops $t/gitops --source $cfg:dev-0011-fffffff1 --digest sha256:"

start "render fails on a tie at the highest seq"
push_cfg dev-4-aaaaaaa dev-4-bbbbbbb dev-11-ccccccc dev-011-ddddddd
render dev "$t/gitops" "$t/cu.yaml"
want_rc 1
want_out "two tags have the highest seq"
no_log "configupdater"

start "render ignores a tie below the highest seq"
push_cfg dev-4-aaaaaaa dev-4-bbbbbbb dev-5-ccccccc
render dev "$t/gitops" "$t/cu.yaml"
want_rc 0
want_out "TAG=dev-5-ccccccc"

start "render fails when no tag matches"
push_cfg prod-1-aaaaaaa
render dev "$t/gitops" "$t/cu.yaml"
want_rc 1
want_out "no tag in $cfg matches dev-<seq>-<rev>"

start "render rejects a bad ENV_PREFIX"
render 'dev.*' "$t/gitops" "$t/cu.yaml"
want_rc 2

start "render needs configupdater"
push_cfg dev-1-aaaaaaa
out=$(PATH="$t/bin" sh "$root/examples/ci/render-newest.sh" "$cfg" dev "$t/gitops" "$t/cu.yaml" 2>&1); rc=$?
want_rc 2
want_out "configupdater not found"
no_log "resolve"

start "render stops when lint finds problems"
push_cfg dev-1-aaaaaaa
export STUB_LINT_RC=1
render dev "$t/gitops" "$t/cu.yaml"
unset STUB_LINT_RC
want_rc 1
no_log "configupdater render"

[ "$failed" = 0 ] && echo "ok: $n script tests"
exit "$failed"
