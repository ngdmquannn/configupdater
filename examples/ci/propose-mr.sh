#!/bin/sh
# Propose what render-newest.sh wrote in a GitLab merge request.
#
#   PUBLISH_BRANCH=main propose-mr.sh KIND GITOPS_DIR NAME SOURCE TAG DIGEST
#
# KIND        config, for the app-config/ Components render writes, or
#             alerts, for the app-alerts/ directories render-alerts writes
# GITOPS_DIR  top of the Git checkout that render-newest.sh wrote into
# NAME        the ConfigUpdater's metadata.name (shop-api-prod)
# SOURCE      repository render-newest.sh read (registry.example.com/shop/api-config)
# TAG, DIGEST TAG= and DIGEST= of render-newest.sh
#
# PUBLISH_BRANCH names the branch the checkout was rendered from and the
# merge request targets. Like publish-oci.sh, the script proposes only when
# HEAD, detached or not, is the tip of origin/PUBLISH_BRANCH. A retried job
# for an older commit proposes nothing and exits 0; any other HEAD exits 1.
#
# It commits, on top of HEAD and without touching the index, only the files
# the renderer writes, changed or untracked, unless .gitignore excludes them:
#   - config: **/app-config/kustomization.yaml, **/app-config/[!.]*.patch.yaml
#   - alerts: **/app-alerts/kustomization.yaml, **/app-alerts/prometheusrule.yaml
# It refuses, with exit status 1, a commit that changes anything else: a
# path outside that list, a file that isn't a regular file, or a deleted
# file other than a config patch, which render removes when it's stale.
# Nothing changed: it proposes nothing and exits 0.
#
# For alerts, CU_FILE names the ConfigUpdater file in the checkout, and the
# commit must also pass check-alerts-mr.sh, which sits next to this script:
# the alerts-mr-check checks, against CU_FILE as committed in HEAD.
#
# The commit and the merge request title are "config(NAME): TAG" or
# "alerts(NAME): TAG". The branch is configupdater/NAME or
# configupdater-alerts/NAME. When that branch proposes a higher seq already,
# it prints "newer tag already proposed" and exits 0; when it holds the same
# tree, it pushes nothing. Otherwise it force-pushes the branch, with a
# lease on what it fetched, and opens or updates the merge request through
# GitLab push options. The description is generated only: SOURCE:TAG,
# DIGEST, the GitOps commit and the changed directories, never file content.
#
# PUSH_URL is where to push, origin by default. When GITOPS_PUSH_TOKEN is
# set, a credential helper reads it from the environment, so the token never
# shows up in a URL or an argument list. Serialize jobs per environment.
#
# AUTO_MERGE=1, for alerts only (0 or unset is off), asks GitLab to merge once the merge
# request's pipeline succeeds (decision 0005); with config it exits 2.
# Before pushing, it reads the GitOps project from the GitLab API,
# CI_API_V4_URL/projects/GITOPS_PROJECT_ID, with GITOPS_API_TOKEN (scope
# read_api) in a header file, and exits 1 unless "Pipelines must succeed"
# is on and "Skipped pipelines are considered successful" is off.
# AUTO_MERGE_OPTION names the push option:
# merge_request.merge_when_pipeline_succeeds by default; newer GitLab also
# accepts merge_request.auto_merge.
#
# Exit status: 0 proposed or nothing to propose, 1 HEAD isn't on
# PUBLISH_BRANCH, a change outside the allowed files or a project that may
# merge without a passing pipeline, 2 a usage, Git or API error.
#
# Needs git, sed, sort and mktemp, and for AUTO_MERGE curl and tr. See
# decision 0002; the controller replaces this script.
set -eu
export LC_ALL=C

say() { printf 'propose-mr: %s\n' "$*"; }
err() { printf 'propose-mr: %s\n' "$*" >&2; }
[ $# -eq 6 ] || { err "usage: PUBLISH_BRANCH=<branch> propose-mr.sh KIND GITOPS_DIR NAME SOURCE TAG DIGEST"; exit 2; }
kind=$1 gitops_dir=$2 name=$3 source=$4 tag=$5 digest=$6

# Extended regular expressions for the diff-tree lines of allowed changes:
# ":<old mode> <new mode> <old blob> <new blob> <status><tab><path>".
dir='([A-Za-z0-9._-]+/)*'
case $kind in
  config)
    prefix=configupdater label=AppConfig
    specs=':(glob)**/app-config/kustomization.yaml :(glob)**/app-config/[!.]*.patch.yaml'
    # Deleting a patch (new mode 000000) is allowed: render removes stale
    # patches.
    patch='[A-Za-z0-9_-][A-Za-z0-9._-]*\.patch\.yaml'
    allowed="^:[0-7]{6} 100644 [0-9a-f]+ [0-9a-f]+ [AM]	${dir}app-config/(kustomization\\.yaml|$patch)\$"
    allowed="$allowed|^:[0-7]{6} 000000 [0-9a-f]+ [0-9a-f]+ D	${dir}app-config/$patch\$"
    ;;
  alerts)
    prefix=configupdater-alerts label="Alert rules"
    specs=':(glob)**/app-alerts/kustomization.yaml :(glob)**/app-alerts/prometheusrule.yaml'
    allowed="^:[0-7]{6} 100644 [0-9a-f]+ [0-9a-f]+ [AM]	${dir}app-alerts/(kustomization|prometheusrule)\\.yaml\$"
    cu_file=${CU_FILE-}
    case $cu_file in '' | -* | /*) err "set CU_FILE to the ConfigUpdater file, a path in the checkout"; exit 2 ;; esac
    case $0 in */*) here=${0%/*} ;; *) here=. ;; esac
    [ -f "$here/check-alerts-mr.sh" ] || { err "check-alerts-mr.sh isn't next to propose-mr.sh"; exit 2; }
    ;;
  *) err "KIND must be config or alerts"; exit 2 ;;
esac
tools="git sed sort mktemp"
case ${AUTO_MERGE-} in
  "" | 0) auto=0 ;;
  1)
    auto=1 tools="$tools curl tr"
    [ "$kind" = alerts ] || { err "AUTO_MERGE is for alerts only; a person merges every config merge request"; exit 2; }
    option=${AUTO_MERGE_OPTION:-merge_request.merge_when_pipeline_succeeds}
    case $option in merge_request.merge_when_pipeline_succeeds | merge_request.auto_merge) ;;
      *) err "AUTO_MERGE_OPTION must be merge_request.merge_when_pipeline_succeeds or merge_request.auto_merge"; exit 2 ;;
    esac
    case ${CI_API_V4_URL-} in https://*[!A-Za-z0-9._:/-]* | https://) err "CI_API_V4_URL must be an https URL"; exit 2 ;;
      https://*) ;; *) err "AUTO_MERGE needs CI_API_V4_URL, an https URL"; exit 2 ;;
    esac
    case ${GITOPS_PROJECT_ID-} in '' | *[!0-9]*) err "AUTO_MERGE needs GITOPS_PROJECT_ID, the numeric ID of the GitOps project"; exit 2 ;; esac
    [ -n "${GITOPS_API_TOKEN-}" ] || { err "AUTO_MERGE needs GITOPS_API_TOKEN, a token with scope read_api"; exit 2; }
    ;;
  *) err "AUTO_MERGE must be 0, 1 or unset"; exit 2 ;;
esac
for t in $tools; do
  command -v "$t" >/dev/null || { err "$t not found"; exit 2; }
done
[ -d "$gitops_dir" ] || { err "GITOPS_DIR $gitops_dir is not a directory"; exit 2; }
[ "$(printf '%s\n' "$name" | sed -n '/^[a-z0-9]\([a-z0-9.-]\{0,251\}[a-z0-9]\)\{0,1\}$/p')" = "$name" ] ||
  { err "NAME must be a metadata.name such as shop-api-prod"; exit 2; }
case $source in '' | -* | *[!A-Za-z0-9._:/-]*)
  err "SOURCE must be a repository such as registry.example.com/shop/api-config"; exit 2 ;;
esac
case $tag in *[!a-z0-9-]*) seq="" ;; *)
  seq=$(printf '%s\n' "$tag" | sed -n 's/^[a-z0-9-]*[a-z0-9]-\([0-9]\{1,18\}\)-[0-9a-f]\{7,40\}$/\1/p') ;;
esac
[ -n "$seq" ] || { err "TAG must be <env>-<seq>-<rev>, as render-newest.sh prints it"; exit 2; }
[ "$(printf '%s\n' "$digest" | sed -n '/^sha256:[0-9a-f]\{64\}$/p')" = "$digest" ] || { err "DIGEST must be a sha256 digest"; exit 2; }
target=${PUBLISH_BRANCH-}
case $target in '' | -*) err "set PUBLISH_BRANCH to the branch this checkout was rendered from"; exit 2 ;; esac
branch=$prefix/$name title="$kind($name): $tag"
for b in "$target" "$branch"; do
  git check-ref-format --branch "$b" >/dev/null 2>&1 || { err "$b is not a branch name"; exit 2; }
done

# Work on GITOPS_DIR only, never on a repository a Git hook names.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_NAMESPACE
g() { git -C "$gitops_dir" "$@"; }
if [ "$(g rev-parse --show-prefix 2>/dev/null)" != "" ] || [ "$(g rev-parse --is-inside-work-tree 2>/dev/null)" != true ]; then
  err "$gitops_dir is not the top of a Git checkout"; exit 2
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

head=$(g rev-parse --verify 'HEAD^{commit}') || { err "can't read HEAD"; exit 2; }
g fetch --quiet origin "+refs/heads/$target:refs/remotes/origin/$target" || { err "can't fetch $target from origin"; exit 2; }
tip=$(g rev-parse --verify "refs/remotes/origin/$target^{commit}") || { err "can't read origin/$target"; exit 2; }
if [ "$head" != "$tip" ]; then
  if g merge-base --is-ancestor "$head" "$tip" 2>/dev/null; then
    say "HEAD is behind origin/$target ($tip): not the branch tip, nothing proposed"
    exit 0
  fi
  err "HEAD isn't on PUBLISH_BRANCH $target; run this job in a branch pipeline (or fetch more history)"
  exit 1
fi

# A temporary index holds HEAD plus the rendered files.
idx=$work/index
GIT_INDEX_FILE=$idx g read-tree HEAD || { err "can't read the tree of HEAD"; exit 2; }
set -f
for spec in $specs; do
  # git add fails on a pathspec that matches nothing.
  [ -n "$(GIT_INDEX_FILE=$idx g ls-files --cached --others --exclude-standard -- "$spec")" ] || continue
  GIT_INDEX_FILE=$idx g add -A -- "$spec" || { err "can't stage the rendered files"; exit 2; }
done
set +f
tree=$(GIT_INDEX_FILE=$idx g write-tree) || { err "can't write the tree"; exit 2; }
if [ "$tree" = "$(g rev-parse 'HEAD^{tree}')" ]; then
  say "$target already holds this $kind; nothing proposed"
  exit 0
fi

# Check every change against the allowed files: the commit may merge
# without review. Quoted paths, with unusual characters, never match.
g diff-tree -r --no-renames "$head" "$tree" >"$work/diff" || { err "can't diff the tree"; exit 2; }
sed -E "\\#$allowed#d" "$work/diff" >"$work/refused" || { err "can't check the changed files"; exit 2; }
if [ -s "$work/refused" ]; then
  err "refusing to propose changes outside the files the renderer writes:"
  sed 's/^[^	]*	//' "$work/refused" >&2
  exit 1
fi

commit=$(GIT_AUTHOR_NAME=ConfigUpdater GIT_AUTHOR_EMAIL=configupdater@git.example.com \
  GIT_COMMITTER_NAME=ConfigUpdater GIT_COMMITTER_EMAIL=configupdater@git.example.com \
  g commit-tree "$tree" -p "$head" -m "$title") || { err "can't commit"; exit 2; }

# An alert commit may merge without review: run the checks its merge
# request pipeline runs. check-alerts-mr.sh exits 1 or 2, like this script.
[ "$kind" = config ] || sh "$here/check-alerts-mr.sh" "$gitops_dir" "$cu_file" "$head" "$commit" >/dev/null || exit

# The proposal branch, if any: never replace a higher seq.
prev=$(g ls-remote --heads origin "refs/heads/$branch") || { err "can't list $branch on origin"; exit 2; }
prev=${prev%%[!0-9a-f]*}
if [ -n "$prev" ]; then
  g fetch --quiet origin "+refs/heads/$branch:refs/remotes/origin/$branch" || { err "can't fetch $branch"; exit 2; }
  prev=$(g rev-parse --verify "refs/remotes/origin/$branch^{commit}") || { err "can't read origin/$branch"; exit 2; }
  re=$(printf '%s\n' "$kind($name): " | sed 's/[.()]/\\&/g')
  old=$(g log -1 --format=%s "$prev" | sed -En "s/^${re}[a-z0-9-]*-([0-9]{1,18})-[0-9a-f]{7,40}\$/\\1/p")
  if [ -n "$old" ]; then
    pad() { sed -e ':pad' -e 's/^[0-9]\{1,17\}$/0&/' -e 't pad'; }
    a=$(printf '%s\n' "$old" | pad) b=$(printf '%s\n' "$seq" | pad)
    if [ "$a" != "$b" ] && [ "$(printf '%s\n%s\n' "$a" "$b" | sort | sed -n '$p')" = "$a" ]; then
      say "$branch proposes seq $old, above $seq: newer tag already proposed; nothing pushed"
      exit 0
    fi
  fi
  if [ "$(g rev-parse "$prev^{tree}")" = "$tree" ]; then
    say "$branch already holds this tree; nothing pushed"
    exit 0
  fi
fi

# Generated text only. git push -o rejects a newline, but GitLab turns a
# literal \n in the description into one.
# shellcheck disable=SC2016
dirs=$(sed 's,^[^	]*	\(.*\)/[^/]*$,\1,' "$work/diff" | sort -u | sed 's,.*,\\n- `&`,')
# shellcheck disable=SC2016
dirs=$(printf '%s' "$dirs" | sed -n 'H;${x;s/\n//g;p;}')
# shellcheck disable=SC2016
desc=$(printf '%s: `%s:%s`\\nDigest: `%s`\\nGitOps commit: %s\\n\\nChanged directories:\\n%s' \
  "$label" "$source" "$tag" "$digest" "$head" "$dirs")

if [ "$auto" = 1 ]; then
  # The merge waits for a pipeline only if the project says so.
  (umask 077 && printf 'PRIVATE-TOKEN: %s\n' "$GITOPS_API_TOKEN" >"$work/api-header")
  curl -fsS --max-time 30 --retry 3 --proto =https -H "@$work/api-header" "$CI_API_V4_URL/projects/$GITOPS_PROJECT_ID" >"$work/project" ||
    { err "can't read the settings of project $GITOPS_PROJECT_ID from the GitLab API"; exit 2; }
  # Split the JSON at every { and ,. A key then starts a line; a string
  # can't, because a quote inside it is escaped. A missing or repeated key
  # fails the check.
  # shellcheck disable=SC2020 # both characters become a newline
  setting() { tr '{,' '\n\n' <"$work/project" | sed -nE "s/^[[:space:]]*\"$1\"[[:space:]]*:[[:space:]]*([a-z]+).*/\\1/p"; }
  if [ "$(setting only_allow_merge_if_pipeline_succeeds)" != true ] ||
    [ "$(setting allow_merge_on_skipped_pipeline)" != false ]; then
    err "AUTO_MERGE needs \"Pipelines must succeed\" on and \"Skipped pipelines are considered successful\" off in project $GITOPS_PROJECT_ID; nothing pushed"
    exit 1
  fi
fi
set -- push --quiet --force-with-lease="refs/heads/$branch:$prev" \
  -o merge_request.create -o merge_request.target="$target" \
  -o merge_request.title="$title" -o merge_request.description="$desc" \
  -o merge_request.remove_source_branch
[ "$auto" = 0 ] || set -- "$@" -o "$option"
if [ -n "${GITOPS_PUSH_TOKEN-}" ]; then
  # shellcheck disable=SC2016
  set -- -c credential.helper= \
    -c credential.helper='!f() { echo username=oauth2; echo "password=$GITOPS_PUSH_TOKEN"; }; f' "$@"
fi
g "$@" "${PUSH_URL:-origin}" "$commit:refs/heads/$branch" || { err "can't push $branch"; exit 2; }
say "proposed $title on $branch"
