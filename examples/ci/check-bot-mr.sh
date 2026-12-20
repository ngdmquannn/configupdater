#!/bin/sh
# Keep the alerts bot to its own merge requests. Run it in every merge
# request pipeline of the GitOps project.
#
#   check-bot-mr.sh ALERTS_BOT_USER PIPELINE_USER SOURCE_BRANCH ALERTS_CU_FILES
#
# ALERTS_BOT_USER  user name of the bot whose token is GITOPS_ALERTS_PUSH_TOKEN
# PIPELINE_USER    user who started the pipeline, GITLAB_USER_LOGIN
# SOURCE_BRANCH    CI_MERGE_REQUEST_SOURCE_BRANCH_NAME
# ALERTS_CU_FILES  "<name>=<ConfigUpdater file> ...", as alerts-mr-check uses
#
# The alerts bot may merge into PUBLISH_BRANCH, and its merge requests may
# merge on their own once the pipeline passes. alerts-mr-check only runs on
# configupdater-alerts/* branches, so a bot merge request from any other
# branch would pass without it. This check fails such a pipeline: when
# PIPELINE_USER is the bot, SOURCE_BRANCH must be configupdater-alerts/<name>
# for a <name> in ALERTS_CU_FILES. It prints that ConfigUpdater file. Any
# other user passes.
#
# Exit status: 0 passes, 1 the bot on another branch, 2 a usage error.
#
# See decision 0005; the controller replaces this script.
set -eu
export LC_ALL=C

err() { printf 'check-bot-mr: %s\n' "$*" >&2; }
[ $# -eq 4 ] || { err "usage: check-bot-mr.sh ALERTS_BOT_USER PIPELINE_USER SOURCE_BRANCH ALERTS_CU_FILES"; exit 2; }
bot=$1 user=$2 branch=$3 map=$4
[ -n "$bot" ] || { err "set ALERTS_BOT_USER to the user name of the alerts bot"; exit 2; }
if [ "$user" != "$bot" ]; then
  printf 'check-bot-mr: started by %s, not the alerts bot\n' "$user"
  exit 0
fi

name=${branch#configupdater-alerts/} cu=""
if [ "$name" != "$branch" ]; then
  set -f
  for m in $map; do
    [ "${m%%=*}" != "$name" ] || cu=${m#*=}
  done
  set +f
fi
if [ -z "$cu" ]; then
  err "the alerts bot may only open merge requests from configupdater-alerts/<name> for a <name> in ALERTS_CU_FILES, not from $branch"
  exit 1
fi
printf 'check-bot-mr: the alerts bot proposes %s for %s\n' "$branch" "$cu"
