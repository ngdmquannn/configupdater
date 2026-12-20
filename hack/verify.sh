#!/usr/bin/env bash
# Run the checks this repository relies on. With no arguments, run all of
# them (the pre-commit hook does this). Pass names to run a subset:
#
#   hack/verify.sh               # everything
#   hack/verify.sh prose agents  # part of what the CI workflow runs
#
# Checks: go, lint, secrets, yaml, actions, exceptions, fixture, promtool,
# scripts, pins, diagrams, architecture, prose, agents, private-terms.
#
# A check whose tool is missing is skipped with a warning (Go, golangci-lint,
# gitleaks, PyYAML, kubectl or kustomize, promtool, shellcheck, d2). CI runs
# promtool from a pinned prom/prometheus image instead (.github/workflows/ci.yml). The private-terms check reads a local, never-committed list
# of regular expressions from .git/info/private-terms, one per line.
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

check_go() {
  echo "Go"
  if ! command -v go >/dev/null; then warn "go not installed"; return; fi
  local unformatted; unformatted=$(gofmt -l .)
  if [ -n "$unformatted" ]; then bad "gofmt: $unformatted"
  else pass "gofmt"; fi
  if go vet ./... && go test ./... >/dev/null; then pass "go vet and go test"
  else bad "go vet or go test failed (run go test ./...)"; fi
}

check_lint() {
  echo "Go lint"
  if ! command -v golangci-lint >/dev/null; then warn "golangci-lint not installed"; return; fi
  if golangci-lint run ./...; then pass "golangci-lint (includes gosec)"
  else bad "golangci-lint found issues"; fi
}

check_secrets() {
  echo "Secrets"
  if ! command -v gitleaks >/dev/null; then warn "gitleaks not installed"; return; fi
  # Staged changes only; the Security workflow scans the full history.
  if gitleaks git --pre-commit --staged --redact --no-banner --log-level warn .; then
    pass "no secrets in staged changes"
  else bad "gitleaks found a secret in staged changes"; fi
}

check_yaml() {
  echo "YAML"
  if ! python3 -I -c 'import yaml' 2>/dev/null; then warn "PyYAML not installed"; return; fi
  # git ls-files -z keeps file names with spaces intact.
  if python3 -I - <<'EOF'
import os, subprocess, yaml
out = subprocess.run(["git", "ls-files", "-z", "*.yaml", "*.yml"], capture_output=True, check=True).stdout
# A tracked file deleted in the working tree has nothing left to parse.
for f in out.decode().split("\0"):
    if f and os.path.exists(f):
        list(yaml.safe_load_all(open(f)))
EOF
  then pass "all YAML files parse"; else bad "YAML parse error"; fi
}

check_actions() {
  echo "Example actions"
  # Dependabot updates .github/workflows only, so every action an example
  # workflow uses must be pinned to a SHA one of those workflows pins.
  if ! python3 -I -c 'import yaml' 2>/dev/null; then
    if [ -n "${CI-}" ]; then bad "PyYAML not installed (required in CI)"
    else warn "PyYAML not installed"; fi
    return
  fi
  if python3 -I hack/check-actions.py .; then pass "examples/ci pins the action SHAs .github/workflows pins"
  else bad "examples/ci uses an action .github/workflows doesn't pin (hack/check-actions.py)"; fi
  if test/check-actions/run.sh; then pass "hack/check-actions.py passes test/check-actions"
  else bad "test/check-actions/run.sh failed"; fi
}

check_exceptions() {
  echo "Scanner exceptions"
  # Every Trivy and Grype exception has a reason and an expiry that hasn't
  # passed, and every Opengrep suppression names its rule and a reason.
  if ! python3 -I -c 'import yaml' 2>/dev/null; then
    if [ -n "${CI-}" ]; then bad "PyYAML not installed (required in CI)"
    else warn "PyYAML not installed"; fi
    return
  fi
  if python3 -I hack/check-exceptions.py .; then pass "every exception has a reason and a live expiry"
  else bad "an exception is expired or malformed (hack/check-exceptions.py)"; fi
  if test/check-exceptions/run.sh; then pass "hack/check-exceptions.py passes test/check-exceptions"
  else bad "test/check-exceptions/run.sh failed"; fi
}

check_fixture() {
  echo "Kustomize fixture"
  local fixture build=""
  if command -v kustomize >/dev/null; then build="kustomize build"
  elif command -v kubectl >/dev/null; then build="kubectl kustomize"; fi
  if [ -z "$build" ]; then warn "kubectl or kustomize not installed"; return; fi
  # test/e2e/gitops/dev is the tree the kind e2e pushes to Argo CD.
  for fixture in examples/sharded-server/gitops/shard-1 test/e2e/gitops/dev; do
    if $build "$fixture" >/dev/null; then pass "$fixture builds"
    else bad "$fixture does not build"; fi
  done
  # One PrometheusRule per environment the monitoring kustomization lists.
  fixture=examples/alerts/gitops/monitoring
  if [ "$($build "$fixture" | grep -c '^kind: PrometheusRule$')" = 2 ]; then pass "$fixture builds two PrometheusRules"
  else bad "$fixture does not build two PrometheusRules"; fi
}

check_promtool() {
  echo "Alert rules and promtool"
  if ! command -v promtool >/dev/null || ! command -v go >/dev/null; then warn "promtool or go not installed"; return; fi
  # tmp is local; the EXIT trap still sees it while this function runs.
  local tmp env ok=1
  tmp=$(mktemp -d)
  # The developer's file as written, then the rules rendered for dev and prod.
  promtool check rules --lint-fatal examples/alerts/alert-rules.yaml >/dev/null || ok=0
  if go build -o "$tmp/configupdater" ./cmd/configupdater && cp -R examples/alerts/gitops "$tmp/gitops"; then
    for env in dev prod; do
      "$tmp/configupdater" render-alerts --config "examples/alerts/configupdater-$env.yaml" --gitops "$tmp/gitops" \
        --rule-file "$tmp/rules-$env.yaml" examples/alerts/alert-rules.yaml >/dev/null &&
        promtool check rules --lint-fatal "$tmp/rules-$env.yaml" >/dev/null || ok=0
    done
  else ok=0; fi
  rm -rf "$tmp"
  if [ "$ok" = 1 ]; then pass "promtool accepts examples/alerts/alert-rules.yaml and its rendered rules"
  else bad "promtool rejects examples/alerts/alert-rules.yaml or its rendered rules (see hack/verify.sh check_promtool)"; fi
}

check_scripts() {
  echo "Shell scripts"
  local scripts=(examples/ci/*.sh hack/e2e/kind.sh hack/install-syft.sh hack/install-scanner.sh test/ci-scripts/run.sh test/ci-scripts/oras test/check-actions/run.sh test/check-exceptions/run.sh test/install-syft/run.sh test/install-scanner/run.sh)
  # CI must run shellcheck; only a local run may skip it.
  if ! command -v shellcheck >/dev/null; then
    if [ -n "${CI-}" ]; then bad "shellcheck not installed (required in CI)"
    else warn "shellcheck not installed"; fi
  elif shellcheck -s sh "${scripts[@]}"; then pass "shellcheck -s sh"
  else bad "shellcheck found issues"; fi
  # The examples/ci scripts against a stub oras; no cluster or registry.
  if test/ci-scripts/run.sh; then pass "examples/ci scripts pass test/ci-scripts"
  else bad "test/ci-scripts/run.sh failed"; fi
  # hack/install-syft.sh against a stub curl; no network.
  if test/install-syft/run.sh; then pass "hack/install-syft.sh passes test/install-syft"
  else bad "test/install-syft/run.sh failed"; fi
  # hack/install-scanner.sh against a stub curl; no network.
  if test/install-scanner/run.sh; then pass "hack/install-scanner.sh passes test/install-scanner"
  else bad "test/install-scanner/run.sh failed"; fi
}

check_pins() {
  echo "Image pins"
  # build/pins.Dockerfile holds the BuildKit and SBOM scanner pins, which
  # Dependabot can update there. Every other copy must match it, and the
  # Alpine pin of the CLI image's rootfs stage must match the CI examples.
  local bad_pins=0 buildkit sbom promtool alpine f ref
  buildkit=$(sed -nE 's/^FROM ([^ ]+) AS buildkit$/\1/p' build/pins.Dockerfile 2>/dev/null)
  sbom=$(sed -nE 's/^FROM ([^ ]+) AS sbom$/\1/p' build/pins.Dockerfile 2>/dev/null)
  promtool=$(sed -nE 's/^FROM ([^ ]+) AS promtool$/\1/p' build/pins.Dockerfile 2>/dev/null)
  # The image's root filesystem stage: FROM --platform=$BUILDPLATFORM alpine:... AS rootfs
  alpine=$(sed -nE 's/^FROM (--platform=[^ ]+ )?(alpine:[^ ]+) AS rootfs$/\2/p' build/Dockerfile)
  if [ -z "$buildkit" ] || [ -z "$sbom" ] || [ -z "$promtool" ] || [ -z "$alpine" ]; then
    bad "build/pins.Dockerfile needs buildkit, sbom and promtool stages, build/Dockerfile an alpine rootfs stage"; return
  fi
  # pin_check NAME PIN FILE...: each file names the image, always as PIN.
  pin_check() {
    local name=$1 pin=$2; shift 2
    for f in "$@"; do
      grep -qF "$pin" "$f" || { bad "$f doesn't use $pin (from $name)"; bad_pins=1; }
      for ref in $(grep -oE "${pin%%:*}:[^ \"'{,]+" "$f" | sort -u); do
        [ "$ref" = "$pin" ] || { bad "$f uses $ref, not $pin (from $name)"; bad_pins=1; }
      done
    done
  }
  pin_check build/pins.Dockerfile "$buildkit" .github/workflows/ci.yml .github/workflows/release.yml
  pin_check build/pins.Dockerfile "$sbom" .goreleaser.yaml
  pin_check build/pins.Dockerfile "$promtool" .github/workflows/ci.yml examples/ci/gitlab-ci.yml
  pin_check build/Dockerfile "$alpine" examples/ci/gitlab-ci.yml examples/ci/gitlab-render.yml .github/workflows/ci.yml
  [ "$bad_pins" = 0 ] && pass "ci.yml, release.yml, .goreleaser.yaml and examples/ci match the image pins, promtool included"
}

check_diagrams() {
  echo "Diagrams"
  if ! command -v d2 >/dev/null; then warn "d2 not installed"; return; fi
  # Render into an empty directory so a failed render can't pass by
  # comparing the committed SVGs with themselves.
  tmp=$(mktemp -d)
  cp -R docs/diagrams "$tmp/"
  mkdir "$tmp/assets"
  if ! (cd "$tmp/diagrams" && ./render.sh >/dev/null 2>&1); then
    bad "docs/diagrams/render.sh failed"
  else
    local stale=0 svg
    for svg in docs/assets/*.svg; do
      cmp -s "$svg" "$tmp/assets/$(basename "$svg")" || { bad "$svg is out of date, run docs/diagrams/render.sh"; stale=1; }
    done
    [ "$stale" = 0 ] && pass "rendered SVGs match docs/diagrams"
  fi
  rm -rf "$tmp"
}

check_architecture() {
  echo "Architecture"
  # Every package needs a box in the diagram; a comment or a longer path
  # such as internal/renderer doesn't count for internal/render.
  local missing=0 dir rec
  for dir in internal/*/ api/*/; do
    dir=${dir%/}
    grep -vE '^[[:space:]]*#' docs/diagrams/architecture.d2 | grep -qE "(^|[^[:alnum:]_/-])$dir([^[:alnum:]_/-]|$)" ||
      { bad "$dir is missing from docs/diagrams/architecture.d2 (see docs/architecture.md)"; missing=1; }
  done
  [ "$missing" = 0 ] && pass "every package is in docs/diagrams/architecture.d2"
  missing=0
  for rec in docs/decisions/[0-9][0-9][0-9][0-9]-*.md; do
    [ -e "$rec" ] || continue
    grep -qF "]($(basename "$rec"))" docs/decisions/README.md ||
      { bad "docs/decisions/README.md does not link $rec"; missing=1; }
  done
  [ "$missing" = 0 ] && pass "docs/decisions/README.md links every record"
}

check_prose() {
  echo "Prose"
  # Words and characters the writing guidelines rule out. Code blocks are not
  # excluded, so keep these out of examples too.
  if grep -nIE -- '—|\b(just|simple|simply|easy|easily|very|really|seamless|robust|leverage|delve)\b' "${prose_files[@]}"; then
    bad "banned words or em dashes (see AGENTS.md, Writing)"
  else pass "no banned words or em dashes"; fi
}

check_agents() {
  echo "Agent instructions"
  # AGENTS.md is what every agent reads first; keep it short and accurate.
  local lines missing=0 path
  lines=$(wc -l < AGENTS.md | tr -d " ")
  if [ "$lines" -le 150 ]; then pass "AGENTS.md is $lines lines (limit 150)"
  else bad "AGENTS.md is $lines lines; keep it under 150 and move detail to docs"; fi
  for path in $(grep -oE '`[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+/?`' AGENTS.md | tr -d '`' | sort -u); do
    [ -e "$path" ] || { bad "AGENTS.md names $path, which does not exist"; missing=1; }
  done
  [ "$missing" = 0 ] && pass "every path in AGENTS.md exists"
  if grep -qvE '^(@[^ ]+)?$' CLAUDE.md; then bad "CLAUDE.md should only import files (@AGENTS.md)"
  else pass "CLAUDE.md only imports"; fi
}

check_private_terms() {
  echo "Private terms"
  # A linked worktree has a .git file, not a directory; the list lives in the
  # main repository, which --git-common-dir names in both cases.
  local terms_file rc
  terms_file="$(git rev-parse --git-common-dir)/info/private-terms"
  if [ ! -s "$terms_file" ]; then warn "no $terms_file file"; return; fi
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
}

checks=("$@")
[ ${#checks[@]} -eq 0 ] && checks=(go lint secrets yaml actions exceptions fixture promtool scripts pins diagrams architecture prose agents private-terms)
for check in "${checks[@]}"; do
  case $check in
    go) check_go ;;
    lint) check_lint ;;
    secrets) check_secrets ;;
    yaml) check_yaml ;;
    actions) check_actions ;;
    exceptions) check_exceptions ;;
    fixture) check_fixture ;;
    promtool) check_promtool ;;
    scripts) check_scripts ;;
    pins) check_pins ;;
    diagrams) check_diagrams ;;
    architecture) check_architecture ;;
    prose) check_prose ;;
    agents) check_agents ;;
    private-terms) check_private_terms ;;
    *) bad "unknown check: $check" ;;
  esac
done

echo
if [ "$fail" = 0 ]; then echo "All checks passed."; else echo "Some checks failed."; fi
exit "$fail"
