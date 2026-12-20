#!/bin/sh
# End-to-end test on a local kind cluster that already runs Argo CD and a
# plain-HTTP OCI registry. See "Running the e2e test" in CONTRIBUTING.md.
#
#   hack/e2e/kind.sh run       # set up, run E2E_CASES, clean up
#   hack/e2e/kind.sh cleanup   # remove what an E2E_KEEP=1 run left behind
#
# It creates and deletes only objects named after E2E_PREFIX and labelled
# app.kubernetes.io/managed-by=configupdater-e2e, and never touches a
# same-named object without that label. Every cluster tool runs inside the
# kind node through docker exec, because host ports don't reach the registry.
#
# Settings, from the environment:
#   E2E_NODE       kind node container (argo-oci-test-control-plane)
#   E2E_REGISTRY   registry as the node sees it (argo-oci-reg:5000)
#   E2E_PREFIX     name of every object; starts with configupdater-e2e
#   E2E_ARGOCD_NS  Argo CD namespace (argocd)
#   E2E_RUN        run id in repository paths (seconds since the epoch)
#   E2E_IMAGE      image the Deployment runs (registry.k8s.io/pause:3.10)
#   E2E_JOB_IMAGE  image with sh the Job and CronJob run; it must already be
#                  on the node (public.ecr.aws/docker/library/redis:8.10.1-alpine)
#   E2E_APP_PATH   overlay the Application syncs (dev)
#   E2E_TIMEOUT    seconds to wait for a sync (300)
#   E2E_KEEP       1 leaves everything in place for debugging (0)
#   E2E_CASES      cases to run after setup, without the case_ prefix (all)
#
# A case is a function named case_<name> in the Cases section, listed in
# all_cases. It can use the helpers below and fails the run by calling fail.
# Cases run in the order E2E_CASES lists them (all_cases by default), each
# from the state the one before left, so all_cases is in dependency order:
#   publish    v1 as seq 1; every later case needs it
#   update     v2 as seq 2
#   denied     a denied flag as seq 3 is rejected; v2 as seq 4 rolls forward
#   unchanged  a second run of the same AppConfig pushes nothing
#   ordering   seqs 9, 10 and a late 3 render 10; seq 3 never moves dev
#   tie        two tags with seq 11 are rejected; v2 as seq 12 rolls forward
#   job        seq 13 changes the args, so Argo CD re-creates and re-runs the
#              Force Job; a sync operation without a change doesn't re-run it
#   cronjob    v2 as seq 14 reaches the CronJob's template and the next Job
# Each case leaves Argo CD synced to a newer seq than it found, so the next
# can publish. A case that leaves Argo CD unable to sync goes last and says
# so. Cleanup on exit proves that only names outside this run remain: every
# owned name is NotFound and the other names match the snapshot taken before
# setup. Cases share one shell: name a case's variables after it
# (denied_args in case_denied).
# shellcheck disable=SC2016 # the sh -c scripts expand their own arguments
set -eu

: "${E2E_NODE:=argo-oci-test-control-plane}"
: "${E2E_REGISTRY:=argo-oci-reg:5000}"
: "${E2E_PREFIX:=configupdater-e2e}"
: "${E2E_ARGOCD_NS:=argocd}"
: "${E2E_RUN:=$(date +%s)}"
: "${E2E_IMAGE:=registry.k8s.io/pause:3.10}"
: "${E2E_JOB_IMAGE:=public.ecr.aws/docker/library/redis:8.10.1-alpine}"
: "${E2E_APP_PATH:=dev}"
: "${E2E_TIMEOUT:=300}"
: "${E2E_KEEP:=0}"

root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
label=configupdater-e2e                  # value of the managed-by label
repo=$E2E_REGISTRY/$E2E_PREFIX/run-$E2E_RUN
node_dir=/var/tmp/$E2E_PREFIX            # /tmp in the node is noexec
app=applications.argoproj.io
project=appprojects.argoproj.io
appconfig_type=application/vnd.ngdmquannn.configupdater.appconfig.v1+yaml
# The GitOps revision in published tags; any 7 to 40 hex digits will do.
e2e_rev=$(git -C "$root" rev-parse --short=7 HEAD 2>/dev/null) || e2e_rev=0000000
start=$(date +%s)
# digest is what the dev tag points to: the base tree, then each publish.
armed=0 host_tmp="" digest=""

log() { printf '[e2e %4ss] %s\n' "$(($(date +%s) - start))" "$*"; }
fail() { log "FAIL: $*" >&2; exit 1; }
# matches REGEX VALUE: VALUE is a single line that matches REGEX in full.
matches() { [ "$(printf '%s' "$2" | wc -l)" -eq 0 ] && printf '%s' "$2" | grep -Eqx -- "$1"; }
expect() { [ "$3" = "$2" ] || fail "$1: got '$3', want '$2'"; log "ok: $1 is $2"; }

in_node() { docker exec -i "$E2E_NODE" "$@"; }
kn() { in_node kubectl --kubeconfig /etc/kubernetes/admin.conf "$@"; }
template() {
  in_node sed -e "s|__PREFIX__|$E2E_PREFIX|g" -e "s|__ARGOCD_NS__|$E2E_ARGOCD_NS|g" \
    -e "s|__REPO__|$repo|g" -e "s|__APP_PATH__|$E2E_APP_PATH|g" <"$1"
}
deploy_field() { kn -n "$E2E_PREFIX" get deployment configupdater-e2e -o "jsonpath=$1"; }
job_field() { kn -n "$E2E_PREFIX" get job "$1" -o "jsonpath=$2"; }
cron_field() { kn -n "$E2E_PREFIX" get cronjob configupdater-e2e-cron -o "jsonpath=$1"; }
job_log() { kn -n "$E2E_PREFIX" logs "job/$1"; }
# job_done NAME waits up to E2E_TIMEOUT for Job NAME to complete and fails
# at once if it fails. Argo CD can report the app Healthy before a
# re-created Job finishes, so cases wait for the Job.
job_done() {
  done_deadline=$(($(date +%s) + E2E_TIMEOUT))
  while :; do
    job_cond=$(job_field "$1" '{range .status.conditions[?(@.status=="True")]}{.type} {end}' 2>/dev/null) || job_cond=""
    case " $job_cond " in
      *" Complete "*) return 0 ;;
      *" Failed "*)
        job_field "$1" '{range .status.conditions[*]}{.type}: {.message}{"\n"}{end}' >&2 || true
        fail "Job $1 failed" ;;
    esac
    [ "$(date +%s)" -lt "$done_deadline" ] || fail "Job $1 did not complete within ${E2E_TIMEOUT}s"
    sleep 1
  done
}
app_state() {
  kn -n "$E2E_ARGOCD_NS" get "$app" "$E2E_PREFIX" -o \
    'jsonpath={.status.sync.status} {.status.sync.revision} {.status.operationState.phase} {.status.health.status}'
}
conditions() {
  kn -n "$E2E_ARGOCD_NS" get "$1" "$2" -o \
    'jsonpath={range .status.conditions[*]}{.type}: {.message}{"\n"}{end}{.status.operationState.message}' >&2 || true
}

# wait_synced DIGEST [DEADLINE] waits until Argo CD has synced DIGEST and
# the app is Healthy, until DEADLINE in seconds since the epoch (E2E_TIMEOUT
# from now). Health alone says Healthy before anything deploys. A failed read
# is retried until the deadline; a failed sync or Degraded health stops it.
wait_synced() {
  want="Synced $1 Succeeded Healthy" last="" deadline=${2:-$(($(date +%s) + E2E_TIMEOUT))}
  while :; do
    got=$(app_state) || got="could not read the Application"
    [ "$got" != "$want" ] || break
    if [ "$got" != "$last" ]; then
      case $got in *[!' ']*) log "Argo CD: $got" ;; *) log "Argo CD: no status yet" ;; esac
    fi
    last=$got
    case " $got " in *" Failed "* | *" Error "* | *" Degraded "*)
      conditions "$app" "$E2E_PREFIX"; fail "Argo CD reports $got" ;;
    esac
    [ "$(date +%s)" -lt "$deadline" ] || { conditions "$app" "$E2E_PREFIX"; fail "no '$want' after ${E2E_TIMEOUT}s"; }
    sleep 2
  done
  log "Argo CD: $got"
}

# state KIND NAME prints absent, owned or foreign.
state() {
  s=$(kn -n "$E2E_ARGOCD_NS" get "$1" "$2" --ignore-not-found \
    -o 'jsonpath={.metadata.name}/{.metadata.labels.app\.kubernetes\.io/managed-by}') || return 1
  case $s in "") echo absent ;; "$2/$label") echo owned ;; *) echo foreign ;; esac
}
refused=$E2E_PREFIX-refused # an Application the AppProject must refuse
# Every object, in cleanup order: the AppProject must outlive the Applications.
objects="$app:$E2E_PREFIX $app:$refused namespaces:$E2E_PREFIX $project:$E2E_PREFIX secrets:$E2E_PREFIX-repo"

# snapshot prints the count and hash of every Application, AppProject and
# namespace name except the three this run owns, so cleanup can prove it left
# the others alone without the names leaving the node.
snapshot() {
  in_node sh -c 'set -eu; d=$(mktemp -d); trap "rm -rf $d" EXIT; : >"$d/all"
    for r in applications.argoproj.io appprojects.argoproj.io namespaces; do
      kubectl --kubeconfig /etc/kubernetes/admin.conf get "$r" -A \
        -o "jsonpath={range .items[*]}{.metadata.name} {.metadata.namespace}{\"\\n\"}{end}" >"$d/out"
      sed "s|^|$r |" "$d/out" >>"$d/all"
    done
    { grep -Ev "^(applications|appprojects)\.argoproj\.io $1 $2\$|^namespaces $1 \$" "$d/all" || true; } | sort >"$d/kept"
    echo "$(wc -l <"$d/kept") $(sha256sum <"$d/kept" | cut -d" " -f1)"' sh "$E2E_PREFIX" "$E2E_ARGOCD_NS"
}

check_settings() {
  dns='[a-z0-9]([a-z0-9-]*[a-z0-9])?'
  matches 'configupdater-e2e([a-z0-9-]{0,32}[a-z0-9])?' "$E2E_PREFIX" || fail "E2E_PREFIX must start with configupdater-e2e"
  matches '[A-Za-z0-9][A-Za-z0-9_.-]*' "$E2E_NODE" || fail "E2E_NODE is not a container name"
  matches '[A-Za-z0-9.-]+(:[0-9]{1,5})?' "$E2E_REGISTRY" || fail "E2E_REGISTRY must be host[:port]"
  matches "$dns" "$E2E_ARGOCD_NS" || fail "E2E_ARGOCD_NS is not a namespace name"
  matches '[0-9]{1,20}' "$E2E_RUN" || fail "E2E_RUN must be digits"
  matches '[A-Za-z0-9][A-Za-z0-9./:@_-]*' "$E2E_IMAGE" || fail "E2E_IMAGE is not an image reference"
  matches '[A-Za-z0-9][A-Za-z0-9./:@_-]*' "$E2E_JOB_IMAGE" || fail "E2E_JOB_IMAGE is not an image reference"
  matches "$dns" "$E2E_APP_PATH" || fail "E2E_APP_PATH must be one directory name"
  matches '[1-9][0-9]{0,4}' "$E2E_TIMEOUT" || fail "E2E_TIMEOUT must be seconds, without a leading zero"
  matches '[01]' "$E2E_KEEP" || fail "E2E_KEEP must be 0 or 1"
}

check_prereqs() {
  command -v docker >/dev/null || fail "docker not found on this machine"
  [ "$(docker inspect -f '{{.State.Running}}' "$E2E_NODE" 2>/dev/null)" = true ] || fail "kind node $E2E_NODE is not running"
  in_node sh -c 'for t in oras kubectl crictl diff sed sort mktemp sha256sum; do
    command -v "$t" >/dev/null || { echo "$t not found in the kind node" >&2; exit 1; }; done' || fail "missing tools in the node"
  v=$(in_node oras version | sed -n 's/^Version: *//p')
  case $v in "" | 0.* | 1.[01].*) fail "oras ${v:-unknown} in the node; need 1.2 or later" ;; esac
  case $(in_node uname -m) in
    aarch64 | arm64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) fail "unsupported node architecture" ;;
  esac
  kn get namespace "$E2E_ARGOCD_NS" -o name >/dev/null || fail "no namespace $E2E_ARGOCD_NS"
}

# check_job_image checks that E2E_JOB_IMAGE is on the node: the Job and
# CronJob use imagePullPolicy: Never, and the e2e never pulls. It assumes a
# single-node kind cluster, where every pod runs on E2E_NODE. crictl images
# ignores its filter in some versions, so ask for the one image.
check_job_image() {
  img_err=$(in_node crictl inspecti "$E2E_JOB_IMAGE" 2>&1 >/dev/null) ||
    fail "image $E2E_JOB_IMAGE is not on node $E2E_NODE (${img_err:-crictl inspecti failed}); load it with: docker pull $E2E_JOB_IMAGE && kind load docker-image $E2E_JOB_IMAGE --name ${E2E_NODE%-control-plane}"
}

# cleanup [earlier] deletes by exact name, waits for each object, and checks
# that no other name changed since the run's snapshot. It returns 1 if
# anything is left. With earlier it removes an older run before this one, and
# a change since that run's snapshot only warns: it can be someone else's.
cleanup() {
  rc=0
  for o in $objects; do
    delete "${o%%:*}" "${o#*:}" || rc=1
  done
  if in_node test -f "$node_dir/names.before"; then
    before=$(in_node cat "$node_dir/names.before") && after=$(snapshot) || after=unknown
    if [ "$before" = "$after" ]; then log "cleanup: ${after%% *} other names, unchanged"
    elif [ "${1-}" = earlier ]; then log "cleanup: warning: other names changed since the earlier run's snapshot"
    else log "cleanup: other names changed (count and hash: $before, now $after)"; rc=1; fi
  fi
  in_node rm -rf "$node_dir" || rc=1
  for o in $objects; do
    s=$(state "${o%%:*}" "${o#*:}") || s=unknown
    [ "$s" = absent ] || { log "cleanup: ${o%%:*}/${o#*:} is $s"; rc=1; }
  done
  [ "$rc" = 0 ] && log "cleanup: every $E2E_PREFIX name is NotFound"
  return "$rc"
}

# delete KIND NAME [STEP] removes an owned object and waits until it's
# gone. STEP starts each log line: cleanup by default, or setup.
delete() {
  del_step=${3:-cleanup}
  s=$(state "$1" "$2") || return 1
  case $s in
    absent) return 0 ;;
    foreign) log "$del_step: $1/$2 has no managed-by label, left alone"; return 1 ;;
  esac
  case $1 in "$app") wait=120s ;; namespaces) wait=60s ;; *) wait=30s ;; esac
  ns=$E2E_ARGOCD_NS; [ "$1" != namespaces ] || ns="" # namespaces are cluster-scoped
  kn ${ns:+-n "$ns"} delete "$1" "$2" --wait=false >/dev/null || return 1
  if kn ${ns:+-n "$ns"} wait --for=delete "$1/$2" --timeout="$wait" >/dev/null 2>&1; then
    log "$del_step: $1/$2 deleted"; return 0
  fi
  log "$del_step: $1/$2 still there after $wait"
  conditions "$1" "$2"
  if [ "$1" = "$app" ]; then # never patch anything but our own Application
    kn -n "$E2E_ARGOCD_NS" patch "$app" "$2" --type=json \
      -p '[{"op":"remove","path":"/metadata/finalizers"}]' >/dev/null 2>&1 || true
    kn -n "$E2E_ARGOCD_NS" wait --for=delete "$app/$2" --timeout=30s >/dev/null 2>&1 || true
  fi
  return 1
}

on_exit() {
  status=$?
  trap '' INT TERM # a second Ctrl-C mustn't stop cleanup halfway
  trap - EXIT
  if [ "$armed" = 1 ] && [ "$E2E_KEEP" = 1 ]; then
    log "E2E_KEEP=1: everything left in place; remove it with hack/e2e/kind.sh cleanup"
  elif [ "$armed" = 1 ] && ! cleanup; then
    status=1
  fi
  [ -z "$host_tmp" ] || rm -rf "$host_tmp" || true
  if [ "$status" = 0 ]; then log "PASS"; else log "FAIL (exit $status)"; fi
  exit "$status"
}

# setup builds the CLI for the node, pushes the base tree as tag dev, and
# waits until Argo CD runs it.
setup() {
  log "building configupdater for linux/$arch"
  host_tmp=$(mktemp -d "${TMPDIR:-/tmp}/configupdater-e2e.XXXXXX")
  (cd "$root" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -o "$host_tmp/configupdater" ./cmd/configupdater)
  cp -R "$root/test/e2e/gitops" "$host_tmp/gitops"
  [ -z "$(find "$host_tmp/gitops" -name .git)" ] || fail "the staged tree contains .git"

  leftover=0
  for o in $objects; do
    s=$(state "${o%%:*}" "${o#*:}")
    case $s in
      foreign) fail "${o%%:*}/${o#*:} exists without the managed-by label; not touching it" ;;
      owned) leftover=1 ;;
    esac
  done
  if [ "$leftover" = 1 ] || in_node test -e "$node_dir"; then
    log "removing what an earlier run left"
    cleanup earlier || fail "could not remove the earlier run"
  fi
  armed=1
  before=$(snapshot)
  in_node mkdir -p "$node_dir"
  printf '%s\n' "$before" | in_node sh -c 'cat >"$1"' sh "$node_dir/names.before"

  docker cp -q "$host_tmp/configupdater" "$E2E_NODE:$node_dir/configupdater"
  docker cp -q "$host_tmp/gitops" "$E2E_NODE:$node_dir/gitops"
  in_node mkdir "$node_dir/ci"
  for f in render-newest publish-oci; do
    docker cp -q "$root/examples/ci/$f.sh" "$E2E_NODE:$node_dir/ci/$f.sh"
  done
  in_node "$node_dir/configupdater" render -h >/dev/null 2>&1 || fail "configupdater doesn't run in the node"
  in_node sed -i -e "s|__CONFIG_REPO__|$repo/app-config|" "$node_dir/gitops/configupdater/dev.yaml"
  in_node sed -i -e "s|image: registry.k8s.io/pause:3.10|image: $E2E_IMAGE|" "$node_dir/gitops/base/deployment.yaml"
  in_node sed -i -e "s|image: public.ecr.aws/docker/library/redis:8.10.1-alpine|image: $E2E_JOB_IMAGE|" \
    "$node_dir/gitops/base/job.yaml" "$node_dir/gitops/base/cronjob.yaml"

  # As seq 0, so tag dev points to an immutable tag, as publish-oci.sh needs.
  log "pushing the base tree to $repo/gitops:dev-0-$e2e_rev and tagging it dev"
  in_node sh -c 'cd "$1" && oras push --plain-http "$2" .:application/vnd.oci.image.layer.v1.tar+gzip >/dev/null' \
    sh "$node_dir/gitops" "$repo/gitops:dev-0-$e2e_rev"
  in_node oras tag --plain-http "$repo/gitops:dev-0-$e2e_rev" dev >/dev/null
  digest=$(in_node oras resolve --plain-http "$repo/gitops:dev")
  matches 'sha256:[0-9a-f]{64}' "$digest" || fail "oras resolve returned '$digest', not a digest"

  # create, not apply: an object someone made since the label check fails
  # the run instead of being taken over.
  log "creating the namespace, repository Secret, AppProject and Application"
  for f in namespace repository appproject application; do
    template "$root/test/e2e/argocd/$f.yaml" | kn create -f - >/dev/null
  done
  wait_synced "$digest"
  kn -n "$E2E_PREFIX" rollout status deployment/configupdater-e2e --timeout=60s >/dev/null || fail "rollout did not finish"
  expect "Deployment args" '["--v=2"]' "$(deploy_field '{.spec.template.spec.containers[?(@.name=="app")].args}')"
  expect "Deployment image" "$E2E_IMAGE" "$(deploy_field '{.spec.template.spec.containers[?(@.name=="app")].image}')"
  job_done configupdater-e2e-job
  expect "Job args" '["--v=2"]' "$(job_field configupdater-e2e-job '{.spec.template.spec.containers[?(@.name=="app")].args}')"
  expect "Job log" "args: --v=2" "$(job_log configupdater-e2e-job)"
  expect "CronJob args" '["--v=2"]' "$(cron_field '{.spec.jobTemplate.spec.template.spec.containers[?(@.name=="app")].args}')"
  # wait_synced already saw the app Healthy. Argo CD 3 doesn't keep each
  # resource's health in the Application, but the app's is the worst of
  # them, so the CronJob that hasn't run yet doesn't hold it back.
  expect_refused
}

# expect_refused checks that Argo CD can't read the run's app-config
# repository. No webhook checks Applications, so a server dry run passes;
# instead the controller marks the Application with InvalidSpecError.
expect_refused() {
  template "$root/test/e2e/argocd/refused-application.yaml" | kn create -f - >/dev/null
  refused_deadline=$(($(date +%s) + E2E_TIMEOUT))
  while :; do
    refused_out=$(kn -n "$E2E_ARGOCD_NS" get "$app" "$refused" -o \
      'jsonpath={range .status.conditions[*]}{.type}: {.message}{"\n"}{end}') || fail "can't read $app/$refused"
    [ -z "$refused_out" ] || break
    [ "$(date +%s)" -lt "$refused_deadline" ] || fail "$app/$refused has no condition after ${E2E_TIMEOUT}s"
    sleep 1
  done
  expect_in "$app/$refused" "InvalidSpecError: application repo oci://$repo/app-config is not permitted in project '$E2E_PREFIX'" "$refused_out"
  delete "$app" "$refused" setup || fail "could not delete $app/$refused"
}

# Helpers for the cases.

resolve() { in_node oras resolve --plain-http "$repo/$1"; }
# field NAME TEXT prints the value of the NAME= line in TEXT.
field() { printf '%s\n' "$2" | sed -n "s/^$1=//p"; }
show() { printf '%s\n' "$1" | sed 's/^/    /' >&2; }

# push_appconfig FILE SEQ [REV] pushes FILE as app-config.yaml, tagged
# dev-SEQ-REV, to the run's app-config repository, as the application CI does.
push_appconfig() {
  log "pushing $(basename "$1") as $repo/app-config:dev-$2-${3:-$e2e_rev}"
  in_node sh -c 'set -eu; d=$(mktemp -d); trap "rm -rf \"$d\"" EXIT
    cat >"$d/app-config.yaml"; cd "$d"
    oras push --plain-http --artifact-type "$2" "$1" "app-config.yaml:$2" >/dev/null' \
    sh "$repo/app-config:dev-$2-${3:-$e2e_rev}" "$appconfig_type" <"$1"
}

# ci SCRIPT ARG... runs examples/ci/SCRIPT.sh in the node the way a CI job
# does, with this run's configupdater first on PATH. The node has no git, so
# publish-oci.sh runs with PUBLISH_WITHOUT_GIT=1 and copies the whole tree.
ci() {
  ci_script=$1; shift
  in_node sh -c 'd=$1 s=$2; shift 2; PATH=$d:$PATH ORAS_FLAGS=--plain-http PUBLISH_WITHOUT_GIT=1 exec sh "$d/ci/$s.sh" "$@"' \
    sh "$node_dir" "$ci_script" "$@"
}
render_newest() { ci render-newest "$repo/app-config" dev "$node_dir/gitops" "$node_dir/gitops/configupdater/dev.yaml"; }
# publish_oci SEQ [REV] publishes the node's GitOps tree and moves tag dev.
publish_oci() { ci publish-oci "$node_dir/gitops" "$repo/gitops" dev "$1" "${2:-$e2e_rev}"; }

# sync_to DIGEST makes Argo CD re-read tag dev and waits for the rollout.
# Argo CD removes the refresh annotation once it has re-read the tag, so a
# DIGEST that didn't change is checked against a fresh read, not an old one.
# The refresh and the sync share one deadline, E2E_TIMEOUT from now.
sync_to() {
  kn -n "$E2E_ARGOCD_NS" annotate "$app" "$E2E_PREFIX" argocd.argoproj.io/refresh=hard --overwrite >/dev/null
  sync_deadline=$(($(date +%s) + E2E_TIMEOUT))
  while :; do
    sync_ann=$(kn -n "$E2E_ARGOCD_NS" get "$app" "$E2E_PREFIX" \
      -o 'jsonpath={.metadata.annotations.argocd\.argoproj\.io/refresh}') || fail "can't read $app/$E2E_PREFIX"
    [ -n "$sync_ann" ] || break
    [ "$(date +%s)" -lt "$sync_deadline" ] || fail "Argo CD didn't refresh within ${E2E_TIMEOUT}s"
    sleep 1
  done
  wait_synced "$1" "$sync_deadline"
  kn -n "$E2E_PREFIX" rollout status deployment/configupdater-e2e --timeout=60s >/dev/null || fail "rollout did not finish"
}

# sync_now DIGEST starts a sync operation on the Application, as the Sync
# button does, and waits until that operation has succeeded and the app is
# Synced to DIGEST and Healthy. A refresh alone doesn't sync when nothing
# changed, so it can't show what a sync does to an unchanged Job.
sync_now() {
  now_before=$(kn -n "$E2E_ARGOCD_NS" get "$app" "$E2E_PREFIX" -o 'jsonpath={.status.operationState.startedAt}') ||
    fail "can't read $app/$E2E_PREFIX"
  kn -n "$E2E_ARGOCD_NS" patch "$app" "$E2E_PREFIX" --type=merge -p \
    "{\"operation\":{\"initiatedBy\":{\"username\":\"$label\"},\"sync\":{\"revision\":\"$1\"}}}" >/dev/null
  now_deadline=$(($(date +%s) + E2E_TIMEOUT))
  while :; do
    now_op=$(kn -n "$E2E_ARGOCD_NS" get "$app" "$E2E_PREFIX" \
      -o 'jsonpath={.status.operationState.startedAt} {.status.operationState.phase}') || fail "can't read $app/$E2E_PREFIX"
    if [ "${now_op% *}" != "$now_before" ]; then
      case ${now_op##* } in
        Succeeded) break ;;
        Failed | Error) conditions "$app" "$E2E_PREFIX"; fail "the sync started at ${now_op% *} ended ${now_op##* }" ;;
      esac
    fi
    [ "$(date +%s)" -lt "$now_deadline" ] || fail "no sync succeeded within ${E2E_TIMEOUT}s"
    sleep 1
  done
  log "ok: the sync started at ${now_op% *} succeeded"
  wait_synced "$1" "$now_deadline"
}

# expect_args JSON checks the Deployment and its newest Running pod.
expect_args() {
  expect "Deployment args" "$1" "$(deploy_field '{.spec.template.spec.containers[?(@.name=="app")].args}')"
  expect "newest pod args" "$1" "$(kn -n "$E2E_PREFIX" get pod -l app=configupdater-e2e \
    --field-selector=status.phase=Running --sort-by=.metadata.creationTimestamp \
    -o 'jsonpath={.items[-1:].spec.containers[?(@.name=="app")].args}')"
}

# check_artifact TAG pulls the published tree TAG and the AppConfig it was
# rendered from into empty directories, and checks the tree has no .git and
# passes render --check with the source and digest from its own header.
check_artifact() {
  check_out=$(in_node sh -c 'set -eu; d=$(mktemp -d); trap "rm -rf \"$d\"" EXIT
    oras pull --plain-http -o "$d/tree" "$1" >/dev/null
    oras pull --plain-http -o "$d/cfg" "$2" >/dev/null
    g=$(find "$d/tree" -name .git); echo "git=${g:-none}"
    "$3" render --check --config "$d/tree/configupdater/dev.yaml" --gitops "$d/tree" "$d/cfg/app-config.yaml" >&2 && rc=0 || rc=$?
    echo "check=$rc"' sh "$repo/gitops:$1" "$repo/app-config:$1" "$node_dir/configupdater")
  expect ".git in $1" none "$(field git "$check_out")"
  expect "render --check without flags on $1" 0 "$(field check "$check_out")"
}

# publish SEQ FILE JSON pushes FILE as AppConfig seq SEQ, runs both scripts,
# and checks that Argo CD rolls out the published tree with args JSON.
publish() {
  push_appconfig "$2" "$1"
  roll_out "$1" "$3"
}

# roll_out SEQ JSON runs both scripts, which must pick AppConfig
# dev-SEQ-<rev>, and checks that Argo CD rolls out the tree with args JSON.
roll_out() {
  pub_tag=dev-$1-$e2e_rev
  pub_cfg=$(resolve "app-config:$pub_tag")
  pub_out=$(render_newest) || { pub_rc=$?; show "$pub_out"; fail "render-newest.sh exited $pub_rc"; }
  show "$pub_out"
  expect "render-newest.sh TAG" "$pub_tag" "$(field TAG "$pub_out")"
  expect "render-newest.sh SEQ" "$1" "$(field SEQ "$pub_out")"
  expect "render-newest.sh DIGEST" "$pub_cfg" "$(field DIGEST "$pub_out")"
  pub_out=$(publish_oci "$(field SEQ "$pub_out")") || { pub_rc=$?; show "$pub_out"; fail "publish-oci.sh exited $pub_rc"; }
  show "$pub_out"
  pub_digest=$(resolve gitops:dev)
  expect "digest of tag dev" "$(resolve "gitops:$pub_tag")" "$pub_digest"
  [ "$pub_digest" != "$digest" ] || fail "tag dev didn't move"
  sync_to "$pub_digest"
  digest=$pub_digest
  expect_args "$2"
  check_artifact "$pub_tag"
}

# expect_in WHAT NEEDLE TEXT checks that TEXT contains NEEDLE.
expect_in() {
  case $3 in *"$2"*) log "ok: $1 says '$2'" ;; *) show "$3"; fail "$1 doesn't say '$2'" ;; esac
}
# tags REPO prints the tags of the run's REPO, app-config or gitops, sorted.
# Call it in an assignment, so set -e stops the run when oras fails.
tags() {
  tags_out=$(in_node oras repo tags --plain-http "$repo/$1") && [ -n "$tags_out" ] || fail "can't list the tags of $repo/$1"
  printf '%s\n' "$tags_out" | sort
}
# tree_sum prints one hash of every file in the node's GitOps checkout.
tree_sum() {
  in_node sh -c 'cd "$1" && find . -type f ! -path "./.git/*" -exec sha256sum {} + | sort | sha256sum | cut -d" " -f1' sh "$node_dir/gitops"
}

# expect_unpublished TAGS checks that the gitops repository still has
# exactly TAGS and that tag dev still points to $digest.
expect_unpublished() {
  unpub_now=$(tags gitops)
  if [ "$unpub_now" != "$1" ]; then
    log "gitops tags before:"; show "$1"; log "gitops tags now:"; show "$unpub_now"
    fail "the gitops tags changed"
  fi
  log "ok: gitops tags unchanged ($(printf '%s\n' "$1" | wc -l | tr -d ' ') tags)"
  expect "digest of tag dev" "$digest" "$(resolve gitops:dev)"
}

# expect_rejected NEEDLE runs render-newest.sh, which must exit exactly 1,
# say NEEDLE and leave the checkout as it was. A CI job stops there, so
# nothing publishes; the gitops tags and tag dev must not change.
expect_rejected() {
  rej_tags=$(tags gitops)
  rej_tree=$(tree_sum)
  rej_out=$(render_newest 2>&1) && rej_rc=0 || rej_rc=$?
  show "$rej_out"
  expect "render-newest.sh exit status" 1 "$rej_rc"
  expect_in "render-newest.sh" "$1" "$rej_out"
  expect "hash of the GitOps checkout" "$rej_tree" "$(tree_sum)"
  expect_unpublished "$rej_tags"
}

# render_tag TAG renders AppConfig TAG into the node's checkout directly, as
# a job that started before a newer tag was pushed would have.
render_tag() {
  in_node sh -c 'set -eu; d=$(mktemp -d); trap "rm -rf \"$d\"" EXIT
    dg=$(oras resolve --plain-http "$1:$2"); oras pull --plain-http -o "$d" "$1@$dg" >/dev/null
    "$3/configupdater" render --config "$3/gitops/configupdater/dev.yaml" --gitops "$3/gitops" \
      --source "$1:$2" --digest "$dg" "$d/app-config.yaml"' sh "$repo/app-config" "$1" "$node_dir" >&2
}

# Cases. Add case_<name> functions here and their names to all_cases.
all_cases="publish update denied unchanged ordering tie job cronjob"

# case_publish renders v1 into a checkout that has a .git directory, as a CI
# checkout does, and publishes it.
case_publish() {
  in_node mkdir -p "$node_dir/gitops/.git"
  printf 'ref: refs/heads/dev\n' | in_node sh -c 'cat >"$1"' sh "$node_dir/gitops/.git/HEAD"
  publish 1 "$root/test/e2e/app-config/v1.yaml" '["--v=2","--e2e-message=v1"]'
}

# case_update publishes v2 over v1.
case_update() {
  publish 2 "$root/test/e2e/app-config/v2.yaml" '["--v=2","--e2e-message=v2"]'
}

# case_denied pushes a flag the policy denies. Render refuses it, nothing
# publishes, and Argo CD keeps running what it ran before.
case_denied() {
  denied_args=$(deploy_field '{.spec.template.spec.containers[?(@.name=="app")].args}')
  push_appconfig "$root/test/e2e/app-config/denied.yaml" 3
  expect_rejected "e2e-secret-token: denied by the ConfigUpdater policy"
  sync_to "$digest"
  expect_args "$denied_args"
  publish 4 "$root/test/e2e/app-config/v2.yaml" '["--v=2","--e2e-message=v2"]'
}

# case_unchanged runs the job again with no new AppConfig: render writes
# nothing new and publish-oci.sh pushes nothing.
case_unchanged() {
  unchanged_tags=$(tags gitops)
  unchanged_out=$(render_newest) || { unchanged_rc=$?; show "$unchanged_out"; fail "render-newest.sh exited $unchanged_rc"; }
  show "$unchanged_out"
  expect_in "render-newest.sh" "dev/app-config: unchanged" "$unchanged_out"
  unchanged_out=$(publish_oci "$(field SEQ "$unchanged_out")") ||
    { unchanged_rc=$?; show "$unchanged_out"; fail "publish-oci.sh exited $unchanged_rc"; }
  show "$unchanged_out"
  expect_in "publish-oci.sh" "already holds this tree; nothing pushed" "$unchanged_out"
  expect "TAG= of publish-oci.sh" "" "$(field TAG "$unchanged_out")"
  expect_unpublished "$unchanged_tags"
}

# case_ordering pushes seqs 9 and 10, then a late 3 from a slow pipeline.
# The job renders 10. Then a job that rendered the late 3 publishes, and
# tag dev stays on 10.
case_ordering() {
  push_appconfig "$root/test/e2e/app-config/v2.yaml" 9
  push_appconfig "$root/test/e2e/app-config/v1.yaml" 10
  push_appconfig "$root/test/e2e/app-config/v2.yaml" 3 3333333
  roll_out 10 '["--v=2","--e2e-message=v1"]'

  ordering_tags=$(tags gitops)
  render_tag dev-3-3333333 || fail "render of dev-3-3333333 failed"
  ordering_out=$(publish_oci 3 3333333) || { ordering_rc=$?; show "$ordering_out"; fail "publish-oci.sh exited $ordering_rc"; }
  show "$ordering_out"
  expect_in "publish-oci.sh" "seq 10 is above 3; nothing pushed" "$ordering_out"
  expect "TAG= of publish-oci.sh" "" "$(field TAG "$ordering_out")"
  expect_unpublished "$ordering_tags"
  # Put the checkout back to seq 10 for the next case.
  ordering_out=$(render_newest) || { ordering_rc=$?; show "$ordering_out"; fail "render-newest.sh exited $ordering_rc"; }
  expect "render-newest.sh TAG" "dev-10-$e2e_rev" "$(field TAG "$ordering_out")"
}

# case_tie pushes two tags with the highest seq, 11, and different revs.
# Render-newest.sh can't tell which is newer and refuses both; seq 12 then
# rolls forward.
case_tie() {
  push_appconfig "$root/test/e2e/app-config/v1.yaml" 11 1111111
  push_appconfig "$root/test/e2e/app-config/v2.yaml" 11 2222222
  expect_rejected "two tags have the highest seq"
  publish 12 "$root/test/e2e/app-config/v2.yaml" '["--v=2","--e2e-message=v2"]'
}

# case_job publishes an AppConfig that changes the args. Argo CD deletes
# and re-creates the Force=true Job, which runs again with the new args.
# Then it starts a sync operation without a change, which must leave the
# finished Job alone. It publishes whichever of v1 and v2 the Job doesn't
# run, so it works after any case.
case_job() {
  job_uid=$(job_field configupdater-e2e-job '{.metadata.uid}')
  job_msg=v1
  [ "$(job_field configupdater-e2e-job '{.spec.template.spec.containers[?(@.name=="app")].args}')" != '["--v=2","--e2e-message=v1"]' ] || job_msg=v2
  publish 13 "$root/test/e2e/app-config/$job_msg.yaml" "[\"--v=2\",\"--e2e-message=$job_msg\"]"
  # Argo CD can report Healthy before the re-created Job finishes, so wait
  # for the new uid, then for the Job to complete.
  job_deadline=$(($(date +%s) + E2E_TIMEOUT))
  while :; do
    job_new=$(job_field configupdater-e2e-job '{.metadata.uid}' 2>/dev/null) || job_new=""
    [ -z "$job_new" ] || [ "$job_new" = "$job_uid" ] || break
    [ "$(date +%s)" -lt "$job_deadline" ] || fail "Job configupdater-e2e-job was not re-created within ${E2E_TIMEOUT}s"
    sleep 2
  done
  log "ok: Job configupdater-e2e-job was re-created"
  job_done configupdater-e2e-job
  expect "Job args" "[\"--v=2\",\"--e2e-message=$job_msg\"]" \
    "$(job_field configupdater-e2e-job '{.spec.template.spec.containers[?(@.name=="app")].args}')"
  expect "Job log" "args: --v=2 --e2e-message=$job_msg" "$(job_log configupdater-e2e-job)"
  sync_now "$digest"
  expect "Job uid after a sync without a change" "$job_new" "$(job_field configupdater-e2e-job '{.metadata.uid}')"
  # Client-side apply shows as Update; server-side apply would show Apply.
  log "Job field managers: $(job_field configupdater-e2e-job '{range .metadata.managedFields[*]}{.manager}/{.operation} {end}')"
}

# case_cronjob publishes v2. The CronJob's template gets the new args, and a
# Job started from it now runs with them. The CronJob itself never fires
# during a run, so the case starts the Job by hand, with the managed-by label.
case_cronjob() {
  publish 14 "$root/test/e2e/app-config/v2.yaml" '["--v=2","--e2e-message=v2"]'
  expect "CronJob args" '["--v=2","--e2e-message=v2"]' \
    "$(cron_field '{.spec.jobTemplate.spec.template.spec.containers[?(@.name=="app")].args}')"
  in_node sh -c 'set -eu; k="kubectl --kubeconfig /etc/kubernetes/admin.conf -n $1"
    $k create job "$2" --from=cronjob/configupdater-e2e-cron --dry-run=client -o yaml |
      $k label --local -f - app.kubernetes.io/managed-by="$3" -o yaml |
      $k create -f - >/dev/null' sh "$E2E_PREFIX" configupdater-e2e-cron-14 "$label"
  log "started Job configupdater-e2e-cron-14 from the CronJob"
  job_done configupdater-e2e-cron-14
  expect "Job log" "args: --v=2 --e2e-message=v2" "$(job_log configupdater-e2e-cron-14)"
}

# is_case NAME: NAME is listed in all_cases and case_NAME is a shell function.
is_case() {
  matches '[a-z][a-z0-9_]*' "$1" || return 1
  case " $all_cases " in *" $1 "*) ;; *) return 1 ;; esac
  case $(command -V "case_$1" 2>/dev/null | sed -n 1p) in
    "case_$1 is a function" | "case_$1 is a shell function") return 0 ;;
  esac
  return 1
}

main() {
  check_settings
  set -f # case names are words, never globs
  # shellcheck disable=SC2086
  set -- ${E2E_CASES-$all_cases}
  set +f
  for c in "$@"; do
    is_case "$c" || fail "unknown case: $c (known: ${all_cases:-none})"
  done
  command -v go >/dev/null || fail "go not found on this machine"
  check_prereqs
  check_job_image
  trap on_exit EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  setup
  for c in "$@"; do
    t=$(date +%s)
    log "case $c"
    "case_$c"
    log "case $c passed in $(($(date +%s) - t))s"
  done
}

case ${1:-run} in
  run) main ;;
  cleanup)
    check_settings
    check_prereqs
    cleanup || fail "cleanup left something behind"
    log "PASS"
    ;;
  *) echo "usage: hack/e2e/kind.sh [run|cleanup]" >&2; exit 2 ;;
esac
