#!/bin/sh
# Render the newest AppConfig, or alert rules, of one environment into a
# GitOps checkout.
#
#   [RENDER_KIND=alerts RULE_FILE=OUT] render-newest.sh CONFIG_REPO ENV_PREFIX GITOPS_DIR CU_FILE
#
# CONFIG_REPO  OCI repository of the AppConfig artifacts, the ConfigUpdater's
#              spec.source.repository (registry.example.com/shop/api-config);
#              with RENDER_KIND=alerts, the repository of the alert rule
#              artifacts (registry.example.com/shop/api-alerts)
# ENV_PREFIX   tag prefix of the environment (dev)
# GITOPS_DIR   GitOps checkout that render writes into
# CU_FILE      ConfigUpdater file, kept in the checkout outside every overlay
#
# From the tags matching ^<ENV_PREFIX>-[0-9]{1,18}-[0-9a-f]{7,40}$ it picks
# the highest seq, compared as a number, and pulls that tag by digest. Then
# it prints configupdater version on stderr, runs configupdater lint and
# configupdater render, and prints TAG=<tag>, SEQ=<seq without leading
# zeros> and DIGEST=<AppConfig manifest digest> on success. The header of
# every app-config/kustomization.yaml records CONFIG_REPO:<tag> and that
# digest.
#
# RENDER_KIND=alerts renders alert rules instead: the artifact holds
# alert-rules.yaml, pushed with artifact type
# application/vnd.ngdmquannn.configupdater.alertrules.v1+yaml, and the
# script runs configupdater render-alerts with --rule-file RULE_FILE, never
# lint. promtool check rules --lint-fatal checks the developer's file before
# render-alerts, so an expression that only parses inside the namespace
# scope never renders, and RULE_FILE, the rendered rules, after it.
# RENDER_KIND defaults to config.
#
# Two tags with the highest seq fail the job; publish a higher seq to go on.
# A tie below it doesn't matter. One tag with a huge seq pins the
# environment until someone deletes it, the deploy tree tag with the same
# seq that publish-oci.sh pushed, and the configupdater/<name> or
# configupdater-alerts/<name> branch of propose-mr.sh, which never replaces
# a higher seq.
#
# Exit status: 0 rendered, 1 a problem with the configuration (no matching
# tag, two tags with the highest seq, an alert rule file over 64 KiB, lint,
# render or promtool problems), 2 a usage, registry or I/O error.
#
# ORAS_FLAGS holds extra oras options, split on spaces: --plain-http for a
# registry without TLS. Run this script with pull access only: point
# DOCKER_CONFIG at a directory whose config.json holds a pull credential,
# and log in with push access only after it, for publish-oci.sh.
#
# Needs oras 1.1 or later, configupdater, sed, sort and mktemp, and for
# alerts promtool from the Prometheus release your cluster runs. See decision
# 0002; the controller replaces this script.
set -eu
export LC_ALL=C

err() { printf 'render-newest: %s\n' "$*" >&2; }
[ $# -eq 4 ] || { err "usage: [RENDER_KIND=alerts RULE_FILE=OUT] render-newest.sh CONFIG_REPO ENV_PREFIX GITOPS_DIR CU_FILE"; exit 2; }
config_repo=$1 env_prefix=$2 gitops_dir=$3 cu_file=$4
case ${RENDER_KIND:-config} in
  config) kind=config name=app-config.yaml ;;
  alerts)
    kind=alerts name=alert-rules.yaml
    rule_file=${RULE_FILE-}
    case $rule_file in '' | -*) err "set RULE_FILE to the path of the rule file for promtool"; exit 2 ;; esac
    ;;
  *) err "RENDER_KIND must be config or alerts"; exit 2 ;;
esac
tools="oras configupdater sed sort mktemp"
[ "$kind" = config ] || tools="$tools promtool wc"
for t in $tools; do
  command -v "$t" >/dev/null || { err "$t not found"; exit 2; }
done

case $config_repo in '' | -* | *[!A-Za-z0-9._:/-]*)
  err "CONFIG_REPO must be a repository such as registry.example.com/shop/api-config"; exit 2 ;;
esac
case $env_prefix in '' | -* | *- | *[!a-z0-9-]*)
  err "ENV_PREFIX must match ^[a-z0-9]([a-z0-9-]*[a-z0-9])?\$"; exit 2 ;;
esac

set -f # ORAS_FLAGS is split into words, never globbed
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# shellcheck disable=SC2086
oras repo tags ${ORAS_FLAGS-} "$config_repo" >"$work/tags" || { err "can't list the tags of $config_repo"; exit 2; }

# Each matching tag becomes "<seq padded to 18 digits> <tag>", so a plain
# sort orders by seq as a number, with no precision limit.
sed -n "s/^\\($env_prefix-\\([0-9]\\{1,18\\}\\)-[0-9a-f]\\{7,40\\}\\)\$/\\2 \\1/p" "$work/tags" |
  sed -e ':pad' -e 's/^[0-9]\{1,17\} /0&/' -e 't pad' | sort >"$work/candidates"
newest=$(sed -n '$p' "$work/candidates")
[ -n "$newest" ] || { err "no tag in $config_repo matches $env_prefix-<seq>-<rev>"; exit 1; }
seq=${newest%% *} tag=${newest#* }
# The list is sorted, so a tie at the highest seq means some line other than
# the last ($!) starts with the same padded seq.
if [ -n "$(sed -n "\$!s/^$seq //p" "$work/candidates" | sed -n '$p')" ]; then
  err "two tags have the highest seq; publish a higher one:"
  sed -n "s/^$seq //p" "$work/candidates" >&2
  exit 1
fi

# shellcheck disable=SC2086
digest=$(oras resolve ${ORAS_FLAGS-} "$config_repo:$tag") || { err "can't resolve $config_repo:$tag"; exit 2; }
[ "$(printf '%s\n' "$digest" | sed -n '/^sha256:[0-9a-f]\{64\}$/p')" = "$digest" ] ||
  { err "oras resolve returned something other than a sha256 digest"; exit 2; }
err "rendering $config_repo:$tag ($digest)"

# Pull by digest, so a tag moved since the resolve can't change what renders.
mkdir "$work/pull"
# shellcheck disable=SC2086
oras pull ${ORAS_FLAGS-} -o "$work/pull" "$config_repo@$digest" >/dev/null || { err "can't pull $config_repo@$digest"; exit 2; }
file=$work/pull/$name
if [ -L "$file" ] || [ ! -f "$file" ]; then
  err "$config_repo:$tag has no regular file $name"; exit 1
fi

# Show which build checks the file. Before v0.1.1 configupdater had no
# version command, so a failure here doesn't stop the job.
configupdater version >&2 || true
# configupdater exits 0, 1 or 2; exit passes its status on. render-alerts
# applies every check itself; lint knows only AppConfig files.
if [ "$kind" = alerts ]; then
  # render-alerts has the same limit; check it before promtool reads the file.
  size=$(wc -c <"$file") || { err "can't read $file"; exit 2; }
  [ "$size" -le 65536 ] || { err "$config_repo:$tag: alert-rules.yaml is larger than 65536 bytes"; exit 1; }
  promtool check rules --lint-fatal "$file" || { err "promtool rejects $config_repo:$tag"; exit 1; }
  configupdater render-alerts --config "$cu_file" --gitops "$gitops_dir" \
    --source "$config_repo:$tag" --digest "$digest" --rule-file "$rule_file" "$file" || exit
  promtool check rules --lint-fatal "$rule_file" || { err "promtool rejects the rendered rules"; exit 1; }
else
  configupdater lint "$file" || exit
  configupdater render --config "$cu_file" --gitops "$gitops_dir" \
    --source "$config_repo:$tag" --digest "$digest" "$file" || exit
fi
seq=$(printf '%s\n' "$seq" | sed 's/^0*\([0-9]\)/\1/')
printf 'TAG=%s\nSEQ=%s\nDIGEST=%s\n' "$tag" "$seq" "$digest"
