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
# Temporary files, removed on exit even after Ctrl-C.
tmp=""; terms=""
trap 'rm -rf "$tmp"; rm -f "$terms"' EXIT INT TERM
pass() { printf '  ok    %s\n' "$1"; }
warn() { printf '  skip  %s\n' "$1"; }
bad()  { printf '  FAIL  %s\n' "$1"; fail=1; }

# AGENTS.md is left out on purpose: it lists the banned words.
prose_files=(README.md CONTRIBUTING.md SECURITY.md docs/*.md docs/proposals/*.md examples/README.md)

echo "YAML"
if ! python3 -I -c 'import yaml' 2>/dev/null; then warn "PyYAML not installed"
elif python3 -I - $(git ls-files '*.yaml' '*.yml') <<'EOF'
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
  # Render into an empty directory so a failed render can't pass by
  # comparing the committed SVGs with themselves.
  tmp=$(mktemp -d)
  cp -R docs/diagrams "$tmp/"
  mkdir "$tmp/assets"
  if ! (cd "$tmp/diagrams" && ./render.sh >/dev/null 2>&1); then
    bad "docs/diagrams/render.sh failed"
  else
    stale=0
    for svg in docs/assets/*.svg; do
      cmp -s "$svg" "$tmp/assets/$(basename "$svg")" || { bad "$svg is out of date, run docs/diagrams/render.sh"; stale=1; }
    done
    [ "$stale" = 0 ] && pass "rendered SVGs match docs/diagrams"
  fi
  rm -rf "$tmp"
else warn "d2 not installed"; fi

echo "Prose"
# Words and characters the writing guidelines rule out. Code blocks are not
# excluded, so keep these out of examples too.
if grep -nIE -- '—|\b(just|simple|simply|easy|easily|very|really|seamless|robust|leverage|delve)\b' "${prose_files[@]}"; then
  bad "banned words or em dashes (see AGENTS.md, Writing)"
else pass "no banned words or em dashes"; fi

echo "Agent instructions"
# AGENTS.md is what every agent reads first; keep it short and accurate.
agents_lines=$(wc -l < AGENTS.md | tr -d " ")
if [ "$agents_lines" -le 150 ]; then pass "AGENTS.md is $agents_lines lines (limit 150)"
else bad "AGENTS.md is $agents_lines lines; keep it under 150 and move detail to docs"; fi
missing=0
for path in $(grep -oE '`[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+/?`' AGENTS.md | tr -d '`' | sort -u); do
  [ -e "$path" ] || { bad "AGENTS.md names $path, which does not exist"; missing=1; }
done
[ "$missing" = 0 ] && pass "every path in AGENTS.md exists"
if grep -qvE '^(@[^ ]+)?$' CLAUDE.md; then bad "CLAUDE.md should only import files (@AGENTS.md)"
else pass "CLAUDE.md only imports"; fi

echo "Private terms"
terms_file=.git/info/private-terms
if [ -s "$terms_file" ]; then
  # Drop blank lines and comments: an empty pattern would match every line.
  terms=$(mktemp)
  grep -vE '^[[:space:]]*(#|$)' "$terms_file" > "$terms"
  # grep exits 0 on a match, 1 on no match and 2 or more on an error such as
  # a bad pattern; only "no match" counts as clean.
  git grep -nIiE -f "$terms"; rc=$?
  case $rc in
    1) pass "no private terms in tracked files" ;;
    0) bad "tracked files contain terms from $terms_file" ;;
    *) bad "could not search tracked files (bad pattern in $terms_file?)" ;;
  esac
  git log --all -p | grep -qiE -f "$terms"; rc=$?
  case $rc in
    1) pass "no private terms in history" ;;
    0) bad "git history contains terms from $terms_file" ;;
    *) bad "could not search history (bad pattern in $terms_file?)" ;;
  esac
  rm -f "$terms"
else warn "no $terms_file file"; fi

echo
if [ "$fail" = 0 ]; then echo "All checks passed."; else echo "Some checks failed."; fi
exit "$fail"
