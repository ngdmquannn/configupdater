#!/bin/sh
# Check an alert change before it merges: what render-alerts writes, in the
# directory the ConfigUpdater names, and nothing else.
#
#   check-alerts-mr.sh GITOPS_DIR CU_FILE BASE HEAD
#
# GITOPS_DIR  top of the GitOps checkout
# CU_FILE     the ConfigUpdater file, relative to GITOPS_DIR
#             (configupdater/prod.yaml)
# BASE        the commit the change starts from: the merge request's diff
#             base, CI_MERGE_REQUEST_DIFF_BASE_SHA, or for propose-mr.sh the
#             branch tip
# HEAD        the commit with the change
#
# It reads spec.alerts.path (P), spec.alerts.rule.name and
# spec.alerts.rule.namespace from CU_FILE as committed in BASE, never from
# the change. It passes only when:
#   - every change from BASE to HEAD adds or modifies, as a regular file,
#     P/app-alerts/kustomization.yaml or P/app-alerts/prometheusrule.yaml
#     (P . means app-alerts/ at the top)
#   - both files in HEAD start with the header render-alerts writes; the
#     rule file may add a "# skipped in <env>: <rule>, ..." line
#   - kustomization.yaml then holds exactly the Kustomization that lists
#     prometheusrule.yaml
#   - prometheusrule.yaml is one document: apiVersion
#     monitoring.coreos.com/v1, kind PrometheusRule, metadata with only
#     name, namespace and labels, name and namespace as in CU_FILE, then
#     spec
#
# The YAML reading is minimal: block style, keys at fixed places, values
# quoted or not. Anything else, such as flow style, tabs or a repeated key,
# fails the check instead of guessing.
#
# Exit status: 0 passes, 1 a change render-alerts doesn't make or a CU_FILE
# without usable spec.alerts values, 2 a usage or Git error.
#
# Needs git, sed, awk and mktemp. See decision 0005; the controller
# replaces this script.
set -eu
export LC_ALL=C

err() { printf 'check-alerts-mr: %s\n' "$*" >&2; }
[ $# -eq 4 ] || { err "usage: check-alerts-mr.sh GITOPS_DIR CU_FILE BASE HEAD"; exit 2; }
gitops_dir=$1 cu_file=$2 base=$3 head=$4
for t in git sed awk mktemp; do
  command -v "$t" >/dev/null || { err "$t not found"; exit 2; }
done
case $cu_file in '' | -* | /*) err "CU_FILE must be a path in the checkout"; exit 2 ;; esac

unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_NAMESPACE
g() { git -C "$gitops_dir" "$@"; }
base=$(g rev-parse --verify --end-of-options "$base^{commit}" 2>/dev/null) || { err "can't read BASE"; exit 2; }
head=$(g rev-parse --verify --end-of-options "$head^{commit}" 2>/dev/null) || { err "can't read HEAD"; exit 2; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

g show "$base:$cu_file" >"$work/cu" 2>/dev/null || { err "$cu_file isn't in $base"; exit 1; }
# cu_value KEY prints the scalar at spec.alerts.KEY of CU_FILE, KEY such as
# path or rule.name. It fails unless there is exactly one.
cu_value() {
  awk -v want="spec.alerts.$1" '
    function indent(s) { match(s, /^ */); return RLENGTH }
    /\t/ { bad = 1 }
    /^(---|\.\.\.)( |$)/ { if (seen) bad = 1; next }
    /^ *(#.*)?$/ { next }
    {
      seen = 1; i = indent($0); l = substr($0, i + 1)
      if (block >= 0 && i > block) next  # inside a block scalar
      block = -1
      while (n > 0 && i <= at[n]) n--
      n++; at[n] = i; key[n] = "?"      # a list item or anything else
      if (l !~ /^[A-Za-z0-9_-]+:( |$)/) next
      k = l; sub(/:.*/, "", k); v = l; sub(/^[^:]*: */, "", v); key[n] = k
      if (v ~ /^[|>][-+0-9]*( +#.*)?$/) block = i
      p = key[1]; for (j = 2; j <= n; j++) p = p "." key[j]
      if (p == want) { found++; val = v }
    }
    BEGIN { block = -1 }
    END {
      if (bad || found != 1) exit 1
      sub(/ +#.*$/, "", val); sub(/ +$/, "", val)
      if (val ~ /^".*"$/ || val ~ /^\047.*\047$/) val = substr(val, 2, length(val) - 2)
      if (val !~ /^[A-Za-z0-9._\/-]+$/) exit 1
      print val
    }' "$work/cu"
}
path=$(cu_value path) || path=""
case /$path/ in
  /./) dir=app-alerts ;;
  //* | *//* | */./* | */../*) dir="" ;;
  *) dir=$path/app-alerts ;;
esac
[ -n "$dir" ] || { err "$cu_file in $base has no usable spec.alerts.path"; exit 1; }
rule_name=$(cu_value rule.name) || { err "$cu_file in $base has no usable spec.alerts.rule.name"; exit 1; }
rule_namespace=$(cu_value rule.namespace) || { err "$cu_file in $base has no usable spec.alerts.rule.namespace"; exit 1; }

# Every change: added or modified, a regular file, one of the two files.
g diff-tree -r --no-renames "$base" "$head" >"$work/diff" || { err "can't diff $base and $head"; exit 2; }
refused=0
while IFS= read -r line; do
  meta=${line%%"	"*} p=${line#*"	"}
  case $meta in
    :[0-7][0-7][0-7][0-7][0-7][0-7]" 100644 "*" "[AM])
      [ "$p" != "$dir/kustomization.yaml" ] && [ "$p" != "$dir/prometheusrule.yaml" ] || continue ;;
  esac
  err "not a change render-alerts makes for $cu_file: $p"
  refused=1
done <"$work/diff"
[ "$refused" = 0 ] || exit 1

# read_file NAME copies $dir/NAME in HEAD to $work/NAME; it must be a
# regular file whose first four lines are the header render-alerts writes.
read_file() {
  f=$dir/$1
  [ "$(g ls-tree "$head" -- "$f" | sed 's/ .*//')" = 100644 ] || { err "$f is missing or not a regular file"; exit 1; }
  g show "$head:$f" >"$work/$1" || { err "can't read $f"; exit 2; }
  [ "$(sed -n -e '1{/^# Code generated by configupdater\. DO NOT EDIT\.$/p;}' \
    -e '2{/^# source: [A-Za-z0-9._:/@-]\{1,\}$/p;}' \
    -e '3{/^# digest: sha256:[0-9a-f]\{64\}$/p;}' \
    -e '4{/^# configupdater: [a-z0-9.-]\{1,\}\/[a-z0-9.-]\{1,\} (environment: [a-z0-9-]\{1,\})$/p;}' \
    "$work/$1" | sed -n '$=')" = 4 ] || { err "$f isn't what render-alerts writes: its header"; exit 1; }
}

read_file kustomization.yaml
want=$(printf '%s\n' 'apiVersion: kustomize.config.k8s.io/v1beta1' 'kind: Kustomization' 'resources:' '  - prometheusrule.yaml')
[ "$(sed '1,4d' "$work/kustomization.yaml")" = "$want" ] ||
  { err "$dir/kustomization.yaml isn't what render-alerts writes"; exit 1; }

read_file prometheusrule.yaml
if ! awk -v name="$rule_name" -v ns="$rule_namespace" '
  NR <= 4 { next }
  NR == 5 && /^# skipped in [a-z0-9-]+: [A-Za-z_:][A-Za-z0-9_:]*(, [A-Za-z_:][A-Za-z0-9_:]*)*$/ { next }
  /\t/ { bad = 1 }
  /^ *$/ { next }
  { match($0, /^ */); i = RLENGTH }
  i == 0 {
    top++
    if (top == 1) bad += ($0 != "apiVersion: monitoring.coreos.com/v1")
    else if (top == 2) bad += ($0 != "kind: PrometheusRule")
    else if (top == 3) bad += ($0 != "metadata:")
    else if (top == 4) bad += ($0 != "spec:")
    else bad = 1  # another key, a comment or a second document
    next
  }
  top < 3 { bad = 1; next }
  top == 3 && i == 2 {
    labels = 0
    if ($0 == "  name: " name) names++
    else if ($0 == "  namespace: " ns) namespaces++
    else if ($0 == "  labels:") { labels = 1; label_keys++ }
    else bad = 1
    next
  }
  top == 3 && !(labels && i >= 4) { bad = 1 }
  END { exit !(bad == 0 && top == 4 && names == 1 && namespaces == 1 && label_keys <= 1) }
' "$work/prometheusrule.yaml"; then
  err "$dir/prometheusrule.yaml isn't what render-alerts writes"
  exit 1
fi
printf 'check-alerts-mr: %s..%s changes only %s\n' "$base" "$head" "$dir"
