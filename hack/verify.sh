#!/usr/bin/env bash
# Run every check this repository relies on. Run it before each commit:
#
#   hack/verify.sh
#
# Optional tools are skipped with a warning when missing (kubectl or
# kustomize, d2). A local, never-committed list of terms that must not appear
# in the repository can be kept in .git/info/private-terms, one regular
# expression per line.
set -uo pipefail
cd "$(git rev-parse --show-toplevel)"

fail=0
pass() { printf '  ok    %s\n' "$1"; }
warn() { printf '  skip  %s\n' "$1"; }
bad()  { printf '  FAIL  %s\n' "$1"; fail=1; }

# AGENTS.md is left out on purpose: it lists the banned words.
prose_files=(README.md CONTRIBUTING.md SECURITY.md docs/*.md docs/proposals/*.md examples/README.md)

echo "YAML"
if python3 -I - $(git ls-files '*.yaml' '*.yml') <<'EOF'
import sys, yaml
for f in sys.argv[1:]:
    list(yaml.safe_load_all(open(f)))
EOF
then pass "all YAML files parse"; else bad "YAML parse error"; fi

echo "Kustomize fixture"
fixture=examples/sharded-server/gitops/shard-1
if command -v kustomize >/dev/null; then build="kustomize build"
elif command -v kubectl >/dev/null; then build="kubectl kustomize"
else build=""; fi
if [ -z "$build" ]; then warn "kubectl or kustomize not installed"
elif $build "$fixture" >/dev/null; then pass "$fixture builds"
else bad "$fixture does not build"; fi

echo "Diagrams"
if command -v d2 >/dev/null; then
  tmp=$(mktemp -d)
  cp -R docs/diagrams docs/assets "$tmp/"
  (cd "$tmp/diagrams" && ./render.sh >/dev/null 2>&1)
  stale=0
  for svg in docs/assets/*.svg; do
    cmp -s "$svg" "$tmp/assets/$(basename "$svg")" || { bad "$svg is out of date, run docs/diagrams/render.sh"; stale=1; }
  done
  [ "$stale" = 0 ] && pass "rendered SVGs match docs/diagrams"
  rm -rf "$tmp"
else warn "d2 not installed"; fi

echo "Prose"
# Words and characters the writing guidelines rule out. Code blocks are not
# excluded, so keep these out of examples too.
if grep -nIE -- '—|\b(simply|easy|very|really|seamless|robust|leverage|delve)\b' "${prose_files[@]}"; then
  bad "banned words or em dashes (see AGENTS.md, Writing)"
else pass "no banned words or em dashes"; fi

echo "Private terms"
terms=.git/info/private-terms
if [ -s "$terms" ]; then
  if git ls-files -z | xargs -0 grep -nIiE -f "$terms" -- 2>/dev/null; then
    bad "tracked files contain terms from $terms"
  else pass "no private terms in tracked files"; fi
  if git log --all -p | grep -qiE -f "$terms"; then
    bad "git history contains terms from $terms"
  else pass "no private terms in history"; fi
else warn "no $terms file"; fi

echo
if [ "$fail" = 0 ]; then echo "All checks passed."; else echo "Some checks failed."; fi
exit "$fail"
