#!/bin/sh
# Publish a rendered GitOps tree as an OCI artifact and move a tag to it.
#
#   publish-oci.sh GITOPS_DIR PUBLISH_REPO MOVING_TAG TAG_SEQ REVISION
#
# GITOPS_DIR    checkout that render-newest.sh wrote into
# PUBLISH_REPO  OCI repository that holds only deploy trees, the Argo CD
#               repoURL without oci:// (registry.example.com/shop/deploy)
# MOVING_TAG    tag the Argo CD targetRevision names, usually the environment
#               (dev); it's also the prefix of the immutable tags
# TAG_SEQ       seq of the AppConfig tag that was rendered
# REVISION      GitOps commit, 7 to 40 lowercase hex digits
#
# It stages a copy of GITOPS_DIR without .git, pulls MOVING_TAG into an
# empty directory and compares the two with diff -r. When they differ, it
# pushes the copy as <MOVING_TAG>-<TAG_SEQ>-<REVISION>, then moves MOVING_TAG
# to it and prints TAG= and DIGEST= lines. It pushes nothing when:
#   - the trees are equal
#   - MOVING_TAG points to an immutable tag with a higher seq than TAG_SEQ,
#     so an older or retried job never moves the environment backward
# An equal seq publishes: a GitOps change with the same AppConfig. Run one
# job at a time per environment; this script doesn't lock.
#
# Exit status: 0 published or nothing to publish, 1 the immutable tag exists
# with other content, 2 a usage, registry or I/O error.
#
# ORAS_FLAGS holds extra oras options, split on spaces: --plain-http for a
# registry without TLS. Log in with oras login --password-stdin before.
#
# Needs oras 1.1 or later, sed, sort, diff, mktemp, cp and find. See
# decision 0002; the controller replaces this script.
set -eu
export LC_ALL=C

layer_type=application/vnd.oci.image.layer.v1.tar+gzip
say() { printf 'publish-oci: %s\n' "$*"; }
err() { printf 'publish-oci: %s\n' "$*" >&2; }
[ $# -eq 5 ] || { err "usage: publish-oci.sh GITOPS_DIR PUBLISH_REPO MOVING_TAG TAG_SEQ REVISION"; exit 2; }
gitops_dir=$1 repo=$2 moving=$3 seq=$4 rev=$5

[ -d "$gitops_dir" ] || { err "GITOPS_DIR $gitops_dir is not a directory"; exit 2; }
case $repo in '' | -* | *[!A-Za-z0-9._:/-]*)
  err "PUBLISH_REPO must be a repository such as registry.example.com/shop/deploy"; exit 2 ;;
esac
case $moving in '' | -* | *- | *[!a-z0-9-]*)
  err "MOVING_TAG must match ^[a-z0-9]([a-z0-9-]*[a-z0-9])?\$"; exit 2 ;;
esac
[ "$(printf '%s\n' "$seq" | sed -n '/^[0-9]\{1,18\}$/p')" = "$seq" ] || { err "TAG_SEQ must be 1 to 18 digits"; exit 2; }
[ "$(printf '%s\n' "$rev" | sed -n '/^[0-9a-f]\{7,40\}$/p')" = "$rev" ] || { err "REVISION must be 7 to 40 lowercase hex digits"; exit 2; }
tag=$moving-$seq-$rev

set -f # ORAS_FLAGS is split into words, never globbed
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# oras_get PATH REF resolves REF and pulls it by digest into the empty
# directory PATH. The digest goes to standard output.
oras_get() {
  # shellcheck disable=SC2086
  d=$(oras resolve ${ORAS_FLAGS-} "$repo$2") || { err "can't resolve $repo$2"; exit 2; }
  [ "$(printf '%s\n' "$d" | sed -n '/^sha256:[0-9a-f]\{64\}$/p')" = "$d" ] ||
    { err "oras resolve returned something other than a sha256 digest"; exit 2; }
  mkdir "$1"
  # shellcheck disable=SC2086
  oras pull ${ORAS_FLAGS-} -o "$1" "$repo@$d" >/dev/null || { err "can't pull $repo@$d"; exit 2; }
  printf '%s\n' "$d"
}
# same PATH: the staged tree equals PATH.
same() {
  rc=0; diff -r "$1" "$work/tree" >/dev/null || rc=$?
  [ "$rc" -le 1 ] || { err "diff -r failed on $1"; exit 2; }
  return "$rc"
}

cp -R "$gitops_dir/." "$work/tree"
find "$work/tree" -name .git -prune -exec rm -rf {} +
[ -z "$(find "$work/tree" -name .git)" ] || { err "can't remove .git from the staged copy"; exit 2; }

# A repository nobody pushed to yet has no tags. Registries word that
# differently; anything else that fails stops the job.
# shellcheck disable=SC2086
if ! oras repo tags ${ORAS_FLAGS-} "$repo" >"$work/tags" 2>"$work/err"; then
  case $(cat "$work/err") in
    *"name unknown"* | *NAME_UNKNOWN* | *"not found"* | *NOT_FOUND*) : >"$work/tags" ;;
    *) cat "$work/err" >&2; err "can't list the tags of $repo"; exit 2 ;;
  esac
fi

if [ -n "$(sed -n "/^$moving\$/p" "$work/tags")" ]; then
  current=$(oras_get "$work/current" ":$moving")
  # Immutable tags with a seq above TAG_SEQ, highest first. Each line is
  # "<seq padded to 18 digits> <tag>"; the marker line "<TAG_SEQ> ~" sorts
  # after every tag of the same seq, so the lines below it are higher.
  { sed -n "s/^\\($moving-\\([0-9]\\{1,18\\}\\)-[0-9a-f]\\{7,40\\}\\)\$/\\2 \\1/p" "$work/tags"
    echo "$seq ~"; } |
    sed -e ':pad' -e 's/^[0-9]\{1,17\} /0&/' -e 't pad' | sort |
    sed -n '/ ~$/,$p' | sed 1d | sort -r >"$work/newer"
  while read -r _ newer; do
    # shellcheck disable=SC2086
    d=$(oras resolve ${ORAS_FLAGS-} "$repo:$newer") || { err "can't resolve $repo:$newer"; exit 2; }
    if [ "$d" = "$current" ]; then
      newer_seq=${newer#"$moving"-}
      say "$moving points to $newer, seq ${newer_seq%-*} is above $seq; nothing pushed"
      exit 0
    fi
  done <"$work/newer"
  if same "$work/current"; then
    say "$repo:$moving already holds this tree; nothing pushed"
    exit 0
  fi
fi

if [ -n "$(sed -n "/^$tag\$/p" "$work/tags")" ]; then
  # An earlier run pushed the tag but didn't move MOVING_TAG. Finish it, as
  # long as the tag holds this tree: immutable tags are never pushed twice.
  digest=$(oras_get "$work/existing" ":$tag")
  same "$work/existing" || { err "$repo:$tag exists and holds another tree"; exit 1; }
  say "$repo:$tag exists with this tree; moving $moving to it"
else
  # shellcheck disable=SC2086
  (cd "$work/tree" && oras push ${ORAS_FLAGS-} "$repo:$tag" ".:$layer_type" >/dev/null) ||
    { err "can't push $repo:$tag"; exit 2; }
  # shellcheck disable=SC2086
  digest=$(oras resolve ${ORAS_FLAGS-} "$repo:$tag") || { err "can't resolve $repo:$tag"; exit 2; }
fi
# shellcheck disable=SC2086
oras tag ${ORAS_FLAGS-} "$repo@$digest" "$moving" >/dev/null || { err "can't move $moving to $repo:$tag"; exit 2; }
say "pushed $repo:$tag and moved $moving to it"
printf 'TAG=%s\nDIGEST=%s\n' "$tag" "$digest"
