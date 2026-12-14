#!/usr/bin/env bash
# Warn when a commit changes more than 300 lines. A reviewer can read about
# that much closely in one sitting; past it, diffs get skimmed and bugs slip
# through. Small commits are also easier to revert and to find with git
# bisect. This is a recommendation: it never blocks a commit or a pull
# request. Generated files don't count.
#
#   hack/commit-size-recommend.sh --staged   # the pre-commit hook
#   hack/commit-size-recommend.sh <commit>   # CI, for each commit in a PR
set -euo pipefail
limit=300
generated=(':(exclude)go.sum' ':(exclude)docs/assets/*.svg')

case "${1:-}" in
  --staged) numstat=$(git diff --cached --numstat -- . "${generated[@]}") ;;
  "") echo "usage: hack/commit-size-recommend.sh --staged | <commit>" >&2; exit 2 ;;
  *) numstat=$(git show --numstat --format= "$1" -- . "${generated[@]}") ;;
esac

# Binary files show "-" instead of counts and add nothing.
changed=$(awk '{ if ($1 != "-") n += $1 + $2 } END { print n + 0 }' <<<"$numstat")
if [ "$changed" -gt "$limit" ]; then
  what="commit $1"
  [ "$1" = --staged ] && what="this commit"
  msg="$what changes $changed lines; consider splitting it into commits of about $limit or fewer so each one is easy to review"
  # GitHub Actions shows this as a warning annotation on the pull request.
  if [ -n "${GITHUB_ACTIONS:-}" ]; then echo "::warning::$msg"; else echo "note: $msg" >&2; fi
fi
