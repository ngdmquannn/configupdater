#!/bin/sh
# Render the newest AppConfig of one environment into a GitOps checkout.
#
#   render-newest.sh CONFIG_REPO ENV_PREFIX GITOPS_DIR CU_FILE
#
# CONFIG_REPO  OCI repository of the AppConfig artifacts, the ConfigUpdater's
#              spec.source.repository (registry.example.com/shop/api-config)
# ENV_PREFIX   tag prefix of the environment (dev)
# GITOPS_DIR   GitOps checkout that render writes into
# CU_FILE      ConfigUpdater file, kept in the checkout outside every overlay
#
# From the tags matching ^<ENV_PREFIX>-[0-9]{1,18}-[0-9a-f]{7,40}$ it picks
# the highest seq, compared as a number, and pulls that tag by digest. Then
# it runs configupdater lint and configupdater render, and prints TAG=<tag>
# and DIGEST=<AppConfig manifest digest> on success. The header of every
# app-config/kustomization.yaml records CONFIG_REPO:<tag> and that digest.
#
# Exit status: 0 rendered, 1 a problem with the configuration (no matching
# tag, two tags with the highest seq, lint or render problems), 2 a usage,
# registry or I/O error.
#
# ORAS_FLAGS holds extra oras options, split on spaces: --plain-http for a
# registry without TLS. Log in with oras login --password-stdin before.
#
# Needs oras 1.1 or later, configupdater, sed, sort and mktemp. See decision
# 0002; the controller replaces this script.
set -eu
export LC_ALL=C

err() { printf 'render-newest: %s\n' "$*" >&2; }
[ $# -eq 4 ] || { err "usage: render-newest.sh CONFIG_REPO ENV_PREFIX GITOPS_DIR CU_FILE"; exit 2; }
config_repo=$1 env_prefix=$2 gitops_dir=$3 cu_file=$4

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
file=$work/pull/app-config.yaml
if [ -L "$file" ] || [ ! -f "$file" ]; then
  err "$config_repo:$tag has no regular file app-config.yaml"; exit 1
fi

set +e
configupdater lint "$file"
rc=$?
[ "$rc" = 0 ] || exit "$rc"
configupdater render --config "$cu_file" --gitops "$gitops_dir" \
  --source "$config_repo:$tag" --digest "$digest" "$file"
rc=$?
[ "$rc" = 0 ] || exit "$rc"
set -e
printf 'TAG=%s\nDIGEST=%s\n' "$tag" "$digest"
