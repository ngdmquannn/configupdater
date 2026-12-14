#!/bin/sh
# Tests of hack/check-actions.py: each case copies .github/workflows and
# examples/ci into a throwaway root, adds one file, and expects the check to
# pass or fail. hack/verify.sh actions runs it.
#
#   test/check-actions/run.sh
set -u
export LC_ALL=C
root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
failed=0 n=0
sha=$(sed -n 's/.*uses: actions\/checkout@\([0-9a-f]\{40\}\).*/\1/p' "$root/.github/workflows/ci.yml" | sed -n 1p)
[ -n "$sha" ] || { echo "can't find the actions/checkout pin in ci.yml" >&2; exit 2; }

# check WANT NAME FILE CONTENT: write CONTENT to FILE under a fresh copy of
# the repo and expect exit status WANT (0 pass, 1 fail, 2 error). It runs in
# this shell, never in a pipeline, so failed and n keep their values.
check() {
  want=$1 name=$2 file=$3 content=$4 n=$((n + 1))
  rm -rf "$t/r"
  mkdir -p "$t/r/.github" "$t/r/examples"
  cp -R "$root/.github/workflows" "$t/r/.github/"
  cp -R "$root/examples/ci" "$t/r/examples/"
  if [ -n "$file" ]; then
    mkdir -p "$(dirname "$t/r/$file")"
    printf '%s\n' "$content" >"$t/r/$file"
  fi
  rc=0
  python3 -I "$root/hack/check-actions.py" "$t/r" >"$t/out" 2>&1 || rc=$?
  if [ "$rc" != "$want" ]; then
    echo "FAIL $name: exit $rc, want $want" >&2
    sed 's/^/  /' "$t/out" >&2
    failed=1
  fi
}

# step LINE prints a workflow whose second step is LINE.
step() {
  printf 'on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@%s\n%s\n' "$sha" "$1"
}

check 0 "the examples as they are" "" ""
check 0 "a pinned step" examples/ci/extra.yml "$(step "      - run: echo ok")"
check 1 "a quoted uses key" examples/ci/extra.yml "$(step '      - "uses": evil/act@main')"
check 1 "a space before the colon" examples/ci/extra.yml "$(step '      - uses : evil/act@main')"
check 1 "a flow mapping with a hash" examples/ci/extra.yml "$(step '      - {name: "a#b", uses: evil/act@main}')"
check 1 "a .yaml file in a subdirectory" examples/ci/sub/extra.yaml "$(step '      - uses: evil/act@main')"
check 1 "a docker action" examples/ci/extra.yml "$(step '      - uses: docker://alpine:3')"
check 1 "a local action" examples/ci/extra.yml "$(step '      - uses: ./local')"
check 1 "a folded scalar" examples/ci/extra.yml "$(step "      - uses: >-
          actions/checkout@$sha")"
check 1 "a changed SHA" examples/ci/extra.yml "$(step "      - uses: actions/checkout@$(printf '%s' "$sha" | tr '0-9a-f' '1-9a-f0')")"
check 1 "a tag instead of a SHA" examples/ci/extra.yml "$(step "      - uses: actions/checkout@v7")"
check 1 "a workflow with no jobs" examples/ci/extra.yml "$(printf 'on: push\nname: no jobs\n')"
check 1 "a job with no steps" examples/ci/extra.yml "$(printf 'on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n')"
check 2 "a file that doesn't parse" examples/ci/extra.yml "$(printf 'jobs: [\n')"

# With no GitHub workflow left in examples/ci, the check must not pass.
n=$((n + 1))
rm -rf "$t/r"
mkdir -p "$t/r/.github" "$t/r/examples/ci"
cp -R "$root/.github/workflows" "$t/r/.github/"
cp "$root/examples/ci/gitlab-ci.yml" "$t/r/examples/ci/"
rc=0
python3 -I "$root/hack/check-actions.py" "$t/r" >"$t/out" 2>&1 || rc=$?
[ "$rc" = 1 ] || { echo "FAIL no example workflow: exit $rc, want 1" >&2; failed=1; }

[ "$failed" = 0 ] && echo "ok: $n check-actions tests"
exit "$failed"
