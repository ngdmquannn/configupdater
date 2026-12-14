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
#   E2E_APP_PATH   overlay the Application syncs (dev)
#   E2E_TIMEOUT    seconds to wait for a sync (300)
#   E2E_KEEP       1 leaves everything in place for debugging (0)
#   E2E_CASES      cases to run after setup, without the case_ prefix (all)
#
# A case is a function named case_<name> in the Cases section. It runs after
# setup, can use the helpers below, and fails the run by calling fail.
# shellcheck disable=SC2016 # the sh -c scripts expand their own arguments
set -eu

: "${E2E_NODE:=argo-oci-test-control-plane}"
: "${E2E_REGISTRY:=argo-oci-reg:5000}"
: "${E2E_PREFIX:=configupdater-e2e}"
: "${E2E_ARGOCD_NS:=argocd}"
: "${E2E_RUN:=$(date +%s)}"
: "${E2E_IMAGE:=registry.k8s.io/pause:3.10}"
: "${E2E_APP_PATH:=dev}"
: "${E2E_TIMEOUT:=300}"
: "${E2E_KEEP:=0}"

root=$(cd "$(dirname "$0")/../.." && pwd)
label=configupdater-e2e                  # value of the managed-by label
repo=$E2E_REGISTRY/$E2E_PREFIX/run-$E2E_RUN
node_dir=/var/tmp/$E2E_PREFIX            # /tmp in the node is noexec
app=applications.argoproj.io
project=appprojects.argoproj.io
start=$(date +%s)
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
    -e "s|__REGISTRY__|$E2E_REGISTRY|g" -e "s|__REPO__|$repo|g" -e "s|__APP_PATH__|$E2E_APP_PATH|g" <"$1"
}
deploy_field() { kn -n "$E2E_PREFIX" get deployment configupdater-e2e -o "jsonpath=$1"; }
app_state() {
  kn -n "$E2E_ARGOCD_NS" get "$app" "$E2E_PREFIX" -o \
    'jsonpath={.status.sync.status} {.status.sync.revision} {.status.operationState.phase} {.status.health.status}'
}
conditions() {
  kn -n "$E2E_ARGOCD_NS" get "$1" "$2" -o \
    'jsonpath={range .status.conditions[*]}{.type}: {.message}{"\n"}{end}{.status.operationState.message}' >&2 || true
}

# wait_synced DIGEST waits until Argo CD has synced DIGEST and the app is
# Healthy. Health alone says Healthy before anything deploys.
wait_synced() {
  want="Synced $1 Succeeded Healthy" last="" deadline=$(($(date +%s) + E2E_TIMEOUT))
  while got=$(app_state) && [ "$got" != "$want" ]; do
    [ "$got" = "$last" ] || case $got in *[!' ']*) log "Argo CD: $got" ;; *) log "Argo CD: no status yet" ;; esac
    last=$got
    [ "$(date +%s)" -lt "$deadline" ] || { conditions "$app" "$E2E_PREFIX"; fail "no '$want' after ${E2E_TIMEOUT}s"; }
    sleep 2
  done
  [ "$got" = "$want" ] || fail "could not read the Application status"
  log "Argo CD: $got"
}

# state KIND NAME prints absent, owned or foreign.
state() {
  s=$(kn -n "$E2E_ARGOCD_NS" get "$1" "$2" --ignore-not-found \
    -o 'jsonpath={.metadata.name}/{.metadata.labels.app\.kubernetes\.io/managed-by}') || return 1
  case $s in "") echo absent ;; "$2/$label") echo owned ;; *) echo foreign ;; esac
}
# Every object, in cleanup order: the AppProject must outlive the Application.
objects="$app:$E2E_PREFIX namespaces:$E2E_PREFIX $project:$E2E_PREFIX secrets:$E2E_PREFIX-repo"

# snapshot prints the count and hash of every Application, AppProject and
# namespace name outside the prefix, so cleanup can prove it left them alone
# without the names leaving the node.
snapshot() {
  in_node sh -c 'set -eu; d=$(mktemp -d); trap "rm -rf $d" EXIT; : >"$d/all"
    for r in applications.argoproj.io appprojects.argoproj.io namespaces; do
      kubectl --kubeconfig /etc/kubernetes/admin.conf get "$r" -A --no-headers \
        -o custom-columns=N:.metadata.name,NS:.metadata.namespace >"$d/out"
      sed "s|^|$r |" "$d/out" >>"$d/all"
    done
    { grep -Ev "^[^ ]+ $1" "$d/all" || true; } | sort >"$d/kept"
    echo "$(wc -l <"$d/kept") $(sha256sum <"$d/kept" | cut -d" " -f1)"' sh "$E2E_PREFIX"
}

check_settings() {
  dns='[a-z0-9]([a-z0-9-]*[a-z0-9])?'
  matches 'configupdater-e2e([a-z0-9-]{0,32}[a-z0-9])?' "$E2E_PREFIX" || fail "E2E_PREFIX must start with configupdater-e2e"
  matches '[A-Za-z0-9][A-Za-z0-9_.-]*' "$E2E_NODE" || fail "E2E_NODE is not a container name"
  matches '[A-Za-z0-9.-]+(:[0-9]{1,5})?' "$E2E_REGISTRY" || fail "E2E_REGISTRY must be host[:port]"
  matches "$dns" "$E2E_ARGOCD_NS" || fail "E2E_ARGOCD_NS is not a namespace name"
  matches '[0-9]{1,20}' "$E2E_RUN" || fail "E2E_RUN must be digits"
  matches '[A-Za-z0-9][A-Za-z0-9./:@_-]*' "$E2E_IMAGE" || fail "E2E_IMAGE is not an image reference"
  matches "$dns" "$E2E_APP_PATH" || fail "E2E_APP_PATH must be one directory name"
  matches '[0-9]{1,5}' "$E2E_TIMEOUT" || fail "E2E_TIMEOUT must be seconds"
  matches '[01]' "$E2E_KEEP" || fail "E2E_KEEP must be 0 or 1"
}

check_prereqs() {
  for t in docker go; do command -v "$t" >/dev/null || fail "$t not found on this machine"; done
  [ "$(docker inspect -f '{{.State.Running}}' "$E2E_NODE" 2>/dev/null)" = true ] || fail "kind node $E2E_NODE is not running"
  in_node sh -c 'for t in oras kubectl diff sed sort mktemp sha256sum; do
    command -v "$t" >/dev/null || { echo "$t not found in the kind node" >&2; exit 1; }; done' || fail "missing tools in the node"
  v=$(in_node oras version | sed -n 's/^Version: *//p')
  case $v in "" | 0.* | 1.0.*) fail "oras ${v:-unknown} in the node; need 1.1 or later" ;; esac
  case $(in_node uname -m) in
    aarch64 | arm64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) fail "unsupported node architecture" ;;
  esac
  kn get namespace "$E2E_ARGOCD_NS" -o name >/dev/null || fail "no namespace $E2E_ARGOCD_NS"
}

# cleanup deletes by exact name, waits for each object, and checks that
# nothing outside the prefix changed. It returns 1 if anything is left.
cleanup() {
  rc=0
  for o in $objects; do
    delete "${o%%:*}" "${o#*:}" || rc=1
  done
  if in_node test -f "$node_dir/names.before"; then
    before=$(in_node cat "$node_dir/names.before") && after=$(snapshot) || after=unknown
    if [ "$before" = "$after" ]; then log "cleanup: ${after%% *} names outside the prefix, unchanged"
    else log "cleanup: names outside the prefix changed (count and hash: $before, now $after)"; rc=1; fi
  fi
  in_node rm -rf "$node_dir" || rc=1
  for o in $objects; do
    s=$(state "${o%%:*}" "${o#*:}") || s=unknown
    [ "$s" = absent ] || { log "cleanup: ${o%%:*}/${o#*:} is $s"; rc=1; }
  done
  [ "$rc" = 0 ] && log "cleanup: every $E2E_PREFIX name is NotFound"
  return "$rc"
}

# delete KIND NAME removes an owned object and waits until it's gone.
delete() {
  s=$(state "$1" "$2") || return 1
  case $s in
    absent) return 0 ;;
    foreign) log "cleanup: $1/$2 has no managed-by label, left alone"; return 1 ;;
  esac
  case $1 in "$app") wait=120s ;; namespaces) wait=60s ;; *) wait=30s ;; esac
  ns=$E2E_ARGOCD_NS; [ "$1" != namespaces ] || ns="" # namespaces are cluster-scoped
  kn ${ns:+-n "$ns"} delete "$1" "$2" --wait=false >/dev/null || return 1
  if kn ${ns:+-n "$ns"} wait --for=delete "$1/$2" --timeout="$wait" >/dev/null 2>&1; then
    log "cleanup: $1/$2 deleted"; return 0
  fi
  log "cleanup: $1/$2 still there after $wait"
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
  trap - EXIT
  if [ "$armed" = 1 ] && [ "$E2E_KEEP" = 1 ]; then
    log "E2E_KEEP=1: everything left in place; remove it with hack/e2e/kind.sh cleanup"
  elif [ "$armed" = 1 ] && ! cleanup; then
    status=1
  fi
  [ -z "$host_tmp" ] || rm -rf "$host_tmp"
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
    cleanup || fail "could not remove the earlier run"
  fi
  armed=1
  before=$(snapshot)
  in_node mkdir -p "$node_dir"
  printf '%s\n' "$before" | in_node sh -c 'cat >"$1"' sh "$node_dir/names.before"

  docker cp -q "$host_tmp/configupdater" "$E2E_NODE:$node_dir/configupdater"
  docker cp -q "$host_tmp/gitops" "$E2E_NODE:$node_dir/gitops"
  in_node "$node_dir/configupdater" render -h >/dev/null 2>&1 || fail "configupdater doesn't run in the node"
  in_node sed -i -e "s|__CONFIG_REPO__|$repo/app-config|" "$node_dir/gitops/configupdater/dev.yaml"
  in_node sed -i -e "s|image: registry.k8s.io/pause:3.10|image: $E2E_IMAGE|" "$node_dir/gitops/base/deployment.yaml"

  log "pushing the base tree to $repo/gitops:dev"
  in_node sh -c 'cd "$1" && oras push --plain-http "$2" .:application/vnd.oci.image.layer.v1.tar+gzip >/dev/null' \
    sh "$node_dir/gitops" "$repo/gitops:dev"
  digest=$(in_node oras resolve --plain-http "$repo/gitops:dev")

  log "creating the namespace, repo-creds Secret, AppProject and Application"
  for f in namespace repo-creds appproject application; do
    template "$root/test/e2e/argocd/$f.yaml" | kn apply -f - >/dev/null
  done
  wait_synced "$digest"
  kn -n "$E2E_PREFIX" rollout status deployment/configupdater-e2e --timeout=60s >/dev/null || fail "rollout did not finish"
  expect "Deployment args" '["--v=2"]' "$(deploy_field '{.spec.template.spec.containers[?(@.name=="app")].args}')"
  expect "Deployment image" "$E2E_IMAGE" "$(deploy_field '{.spec.template.spec.containers[?(@.name=="app")].image}')"
}

# Cases. Add case_<name> functions here and their names to all_cases.
all_cases=""

main() {
  check_settings
  cases=${E2E_CASES-$all_cases}
  for c in $cases; do
    if ! matches "[a-z][a-z0-9_]*" "$c" || ! command -v "case_$c" >/dev/null; then fail "unknown case: $c"; fi
  done
  check_prereqs
  trap on_exit EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  setup
  for c in $cases; do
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
