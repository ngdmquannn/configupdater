#!/bin/sh
# Publish a rendered GitOps tree as an OCI artifact and move a tag to it.
#
#   PUBLISH_BRANCH=dev publish-oci.sh GITOPS_DIR PUBLISH_REPO MOVING_TAG TAG_SEQ REVISION
#
# GITOPS_DIR    top of the Git checkout that render-newest.sh wrote into
# PUBLISH_REPO  OCI repository that holds only deploy trees, the Argo CD
#               repoURL without oci:// (registry.example.com/shop/deploy)
# MOVING_TAG    tag the Argo CD targetRevision names, usually the environment
#               (dev); it's also the prefix of the immutable tags
# TAG_SEQ       seq of the AppConfig that was rendered, SEQ= of render-newest.sh
# REVISION      GitOps commit, 7 to 40 lowercase hex digits, a prefix of HEAD
#
# Production MUST use git mode, the default. PUBLISH_BRANCH names the branch
# the checkout deploys. The script fetches it and compares HEAD, which may
# be detached, with origin/PUBLISH_BRANCH:
#   - HEAD is the tip: it publishes
#   - HEAD is an ancestor of the tip, as in a retried job for an older
#     commit: it prints "not the branch tip, nothing published", exits 0
#   - anything else, such as a merge request's merge commit, another branch
#     or a clone too shallow to tell: it exits 1; run the job in a branch
#     pipeline, or fetch more history
# It stages the files Git tracks, as committed in HEAD, plus the files
# render writes: **/app-config/kustomization.yaml and
# **/app-config/[!.]*.patch.yaml, untracked or changed, unless .gitignore
# excludes them. Nothing else untracked ships: no dotfiles such as .netrc,
# no .docker/config.json, no other yaml.
#
# PUBLISH_WITHOUT_GIT=1 is for tests on a directory that isn't a checkout.
# It copies everything in GITOPS_DIR except .git, secrets included, and
# skips the branch tip check.
#
# It pulls MOVING_TAG into an empty directory and compares it with the
# staged tree using diff -r. When they differ, it pushes the tree as
# <MOVING_TAG>-<TAG_SEQ>-<REVISION>, moves MOVING_TAG to it and prints TAG=
# and DIGEST= lines. It pushes nothing when the trees are equal, or when
# MOVING_TAG points to an immutable tag with a higher seq. An equal seq
# publishes: a GitOps change with the same AppConfig.
#
# Jobs MUST be serialized per environment, with a GitLab resource_group or
# GitHub Actions concurrency. The script doesn't lock. It exits 1 when
# MOVING_TAG moves while it runs, or points to a digest that no immutable
# tag names.
#
# Turn on tag immutability for PUBLISH_REPO, with MOVING_TAG excluded, and
# give only this job push access. One AppConfig with a huge seq pins the
# environment: nothing with a lower seq publishes until someone deletes the
# tags with that seq in both repositories.
#
# Exit status: 0 published or nothing to publish, 1 HEAD isn't on
# PUBLISH_BRANCH or a conflict in the registry (the cases above, or the
# immutable tag holds another tree), 2 a usage, Git, registry or I/O error.
#
# ORAS_FLAGS holds extra oras options, split on spaces: --plain-http for a
# registry without TLS. Log in with push access (oras login
# --password-stdin) only now, after render-newest.sh ran with pull access.
#
# Needs oras 1.2 or later, git, sed, sort, diff, mktemp, cp and find. See
# decision 0002; the controller replaces this script.
set -eu
export LC_ALL=C

layer_type=application/vnd.oci.image.layer.v1.tar+gzip
say() { printf 'publish-oci: %s\n' "$*"; }
err() { printf 'publish-oci: %s\n' "$*" >&2; }
[ $# -eq 5 ] || { err "usage: PUBLISH_BRANCH=<branch> publish-oci.sh GITOPS_DIR PUBLISH_REPO MOVING_TAG TAG_SEQ REVISION"; exit 2; }
gitops_dir=$1 repo=$2 moving=$3 seq=$4 rev=$5

case ${PUBLISH_WITHOUT_GIT-} in
  "") git_mode=1 ;;
  1) git_mode=0 ;;
  *) err "PUBLISH_WITHOUT_GIT must be 1 or unset"; exit 2 ;;
esac
tools="oras sed sort diff mktemp cp find"
[ "$git_mode" = 0 ] || tools="$tools git"
for t in $tools; do
  command -v "$t" >/dev/null || { err "$t not found"; exit 2; }
done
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

is_digest() { [ "$(printf '%s\n' "$1" | sed -n '/^sha256:[0-9a-f]\{64\}$/p')" = "$1" ]; }
# not_found FILE: the oras error in FILE says the tag or repository is missing.
not_found() {
  case $(cat "$1") in *"not found"* | *NOT_FOUND* | *"name unknown"* | *NAME_UNKNOWN* | *"manifest unknown"* | *MANIFEST_UNKNOWN*) ;;
    *) return 1 ;;
  esac
}
# resolve REF prints the digest of PUBLISH_REPO REF (:tag).
resolve() {
  # shellcheck disable=SC2086
  r=$(oras resolve ${ORAS_FLAGS-} "$repo$1") || { err "can't resolve $repo$1"; exit 2; }
  is_digest "$r" || { err "oras resolve returned something other than a sha256 digest"; exit 2; }
  printf '%s\n' "$r"
}
# moving_digest prints the digest MOVING_TAG points to, or nothing if it
# doesn't exist.
moving_digest() {
  # shellcheck disable=SC2086
  if r=$(oras resolve ${ORAS_FLAGS-} "$repo:$moving" 2>"$work/err"); then
    is_digest "$r" || { err "oras resolve returned something other than a sha256 digest"; exit 2; }
    printf '%s\n' "$r"
  elif ! not_found "$work/err"; then
    cat "$work/err" >&2; err "can't resolve $repo:$moving"; exit 2
  fi
}
# same DIGEST: the staged tree equals the artifact DIGEST, pulled into an
# empty directory.
same() {
  p=$(mktemp -d "$work/pull.XXXXXX")
  # shellcheck disable=SC2086
  oras pull ${ORAS_FLAGS-} -o "$p" "$repo@$1" >/dev/null || { err "can't pull $repo@$1"; exit 2; }
  rc=0; diff -r "$p" "$work/tree" >/dev/null || rc=$?
  [ "$rc" -le 1 ] || { err "diff -r failed"; exit 2; }
  return "$rc"
}
# pad turns input lines "<seq> <rest>" into "<seq padded to 18 digits>
# <rest>", so a plain sort orders them by seq as a number, with no size limit.
pad() { sed -e ':pad' -e 's/^[0-9]\{1,17\} /0&/' -e 't pad'; }

# Stage the tree.
if [ "$git_mode" = 1 ]; then
  # Work on GITOPS_DIR only, never on a repository named by the caller's
  # environment, as a Git hook sets it.
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_NAMESPACE
  branch=${PUBLISH_BRANCH-}
  case $branch in '' | -*) err "set PUBLISH_BRANCH to the branch this checkout deploys"; exit 2 ;; esac
  git check-ref-format --branch "$branch" >/dev/null 2>&1 || { err "PUBLISH_BRANCH $branch is not a branch name"; exit 2; }
  if [ "$(git -C "$gitops_dir" rev-parse --show-prefix 2>/dev/null)" != "" ] ||
    [ "$(git -C "$gitops_dir" rev-parse --is-inside-work-tree 2>/dev/null)" != true ]; then
    err "$gitops_dir is not the top of a Git checkout; production needs git mode, tests can set PUBLISH_WITHOUT_GIT=1"
    exit 2
  fi
  head=$(git -C "$gitops_dir" rev-parse --verify 'HEAD^{commit}') || { err "can't read HEAD"; exit 2; }
  case $head in "$rev"*) ;; *) err "REVISION $rev isn't HEAD ($head)"; exit 2 ;; esac
  git -C "$gitops_dir" fetch --quiet origin "+refs/heads/$branch:refs/remotes/origin/$branch" ||
    { err "can't fetch $branch from origin"; exit 2; }
  tip=$(git -C "$gitops_dir" rev-parse --verify "refs/remotes/origin/$branch^{commit}") || { err "can't read origin/$branch"; exit 2; }
  # Don't ask whether HEAD is on a branch: GitLab checks out a detached
  # commit even in branch pipelines.
  if [ "$head" != "$tip" ]; then
    if git -C "$gitops_dir" merge-base --is-ancestor "$head" "$tip" 2>/dev/null; then
      say "$rev is behind origin/$branch ($tip): not the branch tip, nothing published"
      exit 0
    fi
    err "HEAD isn't on PUBLISH_BRANCH $branch; run this job in a branch pipeline (or fetch more history)"
    exit 1
  fi
  # A temporary index holds HEAD plus the rendered files, so the user's
  # index stays as it is, and checkout-index writes only what it lists.
  idx=$work/index
  GIT_INDEX_FILE=$idx git -C "$gitops_dir" read-tree HEAD || { err "can't read the tree of HEAD"; exit 2; }
  for spec in ':(glob)**/app-config/kustomization.yaml' ':(glob)**/app-config/[!.]*.patch.yaml'; do
    # git add fails on a pathspec that matches nothing, such as the patch
    # files of a Component with no patches.
    [ -n "$(GIT_INDEX_FILE=$idx git -C "$gitops_dir" ls-files --cached --others --exclude-standard -- "$spec")" ] || continue
    GIT_INDEX_FILE=$idx git -C "$gitops_dir" add -A -- "$spec" || { err "can't stage the rendered app-config files"; exit 2; }
  done
  GIT_INDEX_FILE=$idx git -C "$gitops_dir" checkout-index -a --prefix="$work/tree/" || { err "can't write the staged tree"; exit 2; }
else
  cp -R "$gitops_dir/." "$work/tree"
  find "$work/tree" -name .git -prune -exec rm -rf {} +
fi
[ -z "$(find "$work/tree" -name .git)" ] || { err "can't remove .git from the staged tree"; exit 2; }

# Read MOVING_TAG before the tag list: a tag pushed in between then shows up
# in the list instead of going unnoticed.
current=$(moving_digest)
# shellcheck disable=SC2086
if ! oras repo tags ${ORAS_FLAGS-} "$repo" >"$work/tags" 2>"$work/err"; then
  # A repository nobody pushed to has no tags. Some registries say "not
  # found" for other failures too, so trust it only if MOVING_TAG is
  # missing as well.
  if ! not_found "$work/err" || [ -n "$current" ]; then
    cat "$work/err" >&2; err "can't list the tags of $repo"; exit 2
  fi
  : >"$work/tags"
fi

if [ -n "$current" ]; then
  # Find the immutable tag MOVING_TAG points to, highest seq first.
  sed -n "s/^\\($moving-\\([0-9]\\{1,18\\}\\)-[0-9a-f]\\{7,40\\}\\)\$/\\2 \\1/p" "$work/tags" | pad | sort -r >"$work/candidates"
  found="" found_seq=""
  while read -r s c; do
    d=$(resolve ":$c")
    if [ "$d" = "$current" ]; then found=$c found_seq=$s; break; fi
  done <"$work/candidates"
  if [ -z "$found" ]; then
    err "$moving points to $current, which no $moving-<seq>-<rev> tag names; find out who moved it before publishing"
    exit 1
  fi
  ours=$(printf '%s .\n' "$seq" | pad) ours=${ours% .}
  if [ "$found_seq" != "$ours" ] && [ "$(printf '%s\n%s\n' "$found_seq" "$ours" | sort | sed -n '$p')" = "$found_seq" ]; then
    found_num=${found#"$moving"-}
    say "$moving points to $found, seq ${found_num%-*} is above $seq; nothing pushed"
    exit 0
  fi
  if same "$current"; then
    say "$repo:$moving already holds this tree; nothing pushed"
    exit 0
  fi
fi

if [ -n "$(sed -n "/^$tag\$/p" "$work/tags")" ]; then
  # An earlier run pushed the tag but didn't move MOVING_TAG. Finish it if
  # the tag holds this tree: an immutable tag is never pushed twice.
  digest=$(resolve ":$tag")
  same "$digest" || { err "$repo:$tag exists and holds another tree"; exit 1; }
  say "$repo:$tag exists with this tree"
else
  # shellcheck disable=SC2086
  digest=$(cd "$work/tree" && oras push ${ORAS_FLAGS-} --format 'go-template={{.digest}}' "$repo:$tag" ".:$layer_type") ||
    { err "can't push $repo:$tag"; exit 2; }
  is_digest "$digest" || { err "oras push printed something other than a sha256 digest"; exit 2; }
  say "pushed $repo:$tag"
fi

# Without a lock, this is the last chance to notice another job.
now=$(moving_digest)
[ "$now" = "$current" ] || { err "$moving moved while this job ran: another job published; retry"; exit 1; }
# shellcheck disable=SC2086
oras tag ${ORAS_FLAGS-} "$repo@$digest" "$moving" >/dev/null || { err "can't move $moving to $repo:$tag"; exit 2; }
say "moved $moving to $repo:$tag"
printf 'TAG=%s\nDIGEST=%s\n' "$tag" "$digest"
