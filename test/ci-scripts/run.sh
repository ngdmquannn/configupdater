#!/bin/sh
# Fast tests of examples/ci/render-newest.sh and publish-oci.sh, with no
# cluster or registry: test/ci-scripts/oras stands in for oras, a stub
# configupdater records its calls, and throwaway Git repositories play the
# GitOps checkout. hack/verify.sh scripts runs it.
#
#   test/ci-scripts/run.sh
set -u
export LC_ALL=C
root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
failed=0 n=0

# PATH holds only these tools, so a missing configupdater is really missing.
mkdir "$t/bin" "$t/cu" "$t/home"
for tool in sh sed sort diff mktemp cp find rm mkdir mv cat ls git tr awk wc; do
  ln -s "$(command -v "$tool")" "$t/bin/$tool"
done
cp "$root/test/ci-scripts/oras" "$t/bin/oras"
# A stand-in for curl against the GitLab API: it logs the call and the
# header file, and prints $STUB_REGISTRY/api.json.
cat >"$t/bin/curl" <<'EOF'
#!/bin/sh
echo "curl $*" >>"$STUB_REGISTRY/log"
for a in "$@"; do case $a in @*) echo "curl-header $(cat "${a#@}")" >>"$STUB_REGISTRY/log" ;; esac; done
[ -f "$STUB_REGISTRY/api.json" ] || { echo "curl: (22) The requested URL returned error: 404" >&2; exit 22; }
cat "$STUB_REGISTRY/api.json"
EOF
chmod +x "$t/bin/curl"
cat >"$t/cu/configupdater" <<'EOF'
#!/bin/sh
echo "configupdater $*" >>"$STUB_REGISTRY/log"
case $1 in
  lint) exit "${STUB_LINT_RC:-0}" ;;
  version)
    # Before v0.1.1, configupdater had no version command.
    [ -z "${STUB_NO_VERSION-}" ] || { echo 'configupdater: unknown command "version"' >&2; exit 2; }
    echo "configupdater v0.1.1 (commit 3f9c1e27a0b4, 2026-12-21T10:00:00Z)" ;;
esac
EOF
chmod +x "$t/cu/configupdater"
cat >"$t/cu/promtool" <<'EOF'
#!/bin/sh
echo "promtool $*" >>"$STUB_REGISTRY/log"
case $4 in "${RULE_FILE-}") exit "${STUB_PROMTOOL_OUT_RC:-0}" ;; *) exit "${STUB_PROMTOOL_IN_RC:-0}" ;; esac
EOF
chmod +x "$t/cu/promtool"
# The render-alerts round trip builds configupdater with the developer's Go
# caches; read them before isolate_git moves HOME.
if command -v go >/dev/null; then
  go_cache=$(go env GOCACHE) go_modcache=$(go env GOMODCACHE) go_path=$(go env GOPATH)
fi
# isolate_git keeps the developer's repository and settings out of reach.
# A Git hook, such as pre-commit running hack/verify.sh, exports GIT_DIR and
# GIT_INDEX_FILE for the real repository, so drop every GIT_ variable and
# stop Git from looking above $t. Then ignore the system, global and XDG
# config, where hooks or commit signing could be set, and allow only local
# remotes.
isolate_git() {
  for v in $(env | sed -n 's/^\(GIT_[A-Za-z0-9_]*\)=.*/\1/p'); do unset "$v"; done
  export GIT_CEILING_DIRECTORIES="$t" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null \
    XDG_CONFIG_HOME="$t/home/.config" GIT_ALLOW_PROTOCOL=file HOME="$t/home" \
    GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.com \
    GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.com
}
isolate_git
cfg=registry.example.com/shop/api-config

# start NAME begins a test with an empty registry.
start() {
  n=$((n + 1)) name=$1
  export STUB_REGISTRY="$t/reg-$n"
  mkdir "$STUB_REGISTRY"
  : >"$STUB_REGISTRY/log"
}
bad() { echo "FAIL $name: $*"; printf '%s\n' "$out" | sed 's/^/    /'; failed=1; }
want_rc() { [ "$rc" = "$1" ] || bad "exit status $rc, want $1"; }
want_out() { case $out in *"$1"*) ;; *) bad "output lacks '$1'" ;; esac; }
# logged PREFIX: a call since the log was last cleared starts with PREFIX.
logged() {
  while read -r line; do case $line in "$1"*) return 0 ;; esac; done <"$STUB_REGISTRY/log"
  return 1
}
want_log() { logged "$1" || bad "no call '$1'"; }
no_log() { ! logged "$1" || bad "unexpected call '$1'"; }
oras() { PATH="$t/bin" "$t/bin/oras" "$@"; }
digest() { oras resolve "$1" 2>/dev/null; }

render() { out=$(PATH="$t/bin:$t/cu" sh "$root/examples/ci/render-newest.sh" "$cfg" "$@" 2>&1); rc=$?; }
# push_cfg TAG... pushes an AppConfig under each TAG.
push_cfg() {
  mkdir -p "$t/src" && echo 'kind: AppConfig' >"$t/src/app-config.yaml"
  for tag in "$@"; do (cd "$t/src" && oras push "$cfg:$tag" app-config.yaml:x >/dev/null); done
}
alr=registry.example.com/shop/api-alerts
render_alerts() {
  out=$(PATH="$t/bin:$t/cu" RENDER_KIND=alerts RULE_FILE="$t/rules.yaml" \
    sh "$root/examples/ci/render-newest.sh" "$alr" "$@" 2>&1)
  rc=$?
}
# push_alerts TAG... pushes alert rules under each TAG.
push_alerts() {
  mkdir -p "$t/asrc" && echo 'groups: []' >"$t/asrc/alert-rules.yaml"
  for tag in "$@"; do (cd "$t/asrc" && oras push "$alr:$tag" alert-rules.yaml:x >/dev/null); done
}

pub=registry.example.com/shop/deploy
publish() {
  out=$(PATH="$t/bin" PUBLISH_BRANCH=dev sh "$root/examples/ci/publish-oci.sh" "$1" "$pub" dev "$2" "$3" 2>&1)
  rc=$?
}
# pulled REF prints the files of REF, one path per line.
pulled() {
  rm -rf "$t/pull" && mkdir "$t/pull" && oras pull -o "$t/pull" "$1" >/dev/null &&
    (cd "$t/pull" && find . -type f | sort)
}
# checkout makes a GitOps clone in $g with branch dev pushed to origin.
checkout() {
  g=$t/git-$n
  git -c init.defaultBranch=main init -q --bare "$g.origin"
  git -c init.defaultBranch=main init -q "$g"
  mkdir -p "$g/base" "$g/dev/app-config"
  echo 'kind: Deployment' >"$g/base/deployment.yaml"
  echo 'patches: []' >"$g/dev/app-config/kustomization.yaml"
  echo '.env' >"$g/.gitignore"
  commit "$g" initial
  git -C "$g" remote add origin "$g.origin"
  git -C "$g" push -q origin HEAD:refs/heads/dev
}
commit() { git -C "$1" add -A && git -C "$1" commit -q -m "$2"; }
headrev() { git -C "$g" rev-parse --short=7 HEAD; }
# rendered VALUE writes what render would into the checkout, uncommitted.
rendered() {
  echo "patches: [{path: app.patch.yaml}] # $1" >"$g/dev/app-config/kustomization.yaml"
  echo "value: $1" >"$g/dev/app-config/app.patch.yaml"
}

# The harness itself

start "the tests never read the developer's Git config"
mkdir -p "$t/hostile/xdg/git" "$t/hostile/hooks"
printf '#!/bin/sh\necho ran >>"%s"\n' "$t/hostile/marker" >"$t/hostile/hooks/pre-commit"
chmod +x "$t/hostile/hooks/pre-commit"
printf '[core]\n\thooksPath = %s\n' "$t/hostile/hooks" >"$t/hostile/xdg/git/config"
hostile_commit() {
  d=$(mktemp -d "$t/hostile/repo.XXXXXX")
  git -c init.defaultBranch=main init -q "$d" && echo x >"$d/x" && git -C "$d" add x && git -C "$d" commit -q -m x
}
out=""
# Without isolate_git, the hostile config's hook runs: the probe works.
# shellcheck disable=SC2030,SC2031 # the subshell keeps the changes local
(unset GIT_CONFIG_GLOBAL; export XDG_CONFIG_HOME="$t/hostile/xdg"; hostile_commit)
[ -f "$t/hostile/marker" ] || bad "the probe failed: the hook didn't run without isolate_git"
rm -f "$t/hostile/marker"
# shellcheck disable=SC2030,SC2031 # the subshell keeps the changes local
(export XDG_CONFIG_HOME="$t/hostile/xdg" GIT_CONFIG_GLOBAL="$t/hostile/xdg/git/config"; isolate_git; hostile_commit)
[ ! -f "$t/hostile/marker" ] || bad "a hook from the developer's Git config ran"

# render-newest.sh

start "render picks the highest seq as a number"
push_cfg dev-9-aaaaaaa dev-10-bbbbbbb dev-3-ccccccc dev-0011-fffffff1 devx-99-aaaaaaa dev-99-zz staging-50-aaaaaaa
render dev "$t/gitops" "$t/cu.yaml"
want_rc 0
want_out "TAG=dev-0011-fffffff1"
want_out "SEQ=11"
want_out "DIGEST=$(digest "$cfg:dev-0011-fffffff1")"
want_log "configupdater render --config $t/cu.yaml --gitops $t/gitops --source $cfg:dev-0011-fffffff1 --digest sha256:"

start "render fails on a tie at the highest seq"
push_cfg dev-4-aaaaaaa dev-4-bbbbbbb dev-11-ccccccc dev-011-ddddddd
render dev "$t/gitops" "$t/cu.yaml"
want_rc 1
want_out "two tags have the highest seq"
no_log "configupdater"

start "render ignores a tie below the highest seq"
push_cfg dev-4-aaaaaaa dev-4-bbbbbbb dev-5-ccccccc
render dev "$t/gitops" "$t/cu.yaml"
want_rc 0
want_out "TAG=dev-5-ccccccc"

start "render fails when no tag matches"
push_cfg prod-1-aaaaaaa
render dev "$t/gitops" "$t/cu.yaml"
want_rc 1
want_out "no tag in $cfg matches dev-<seq>-<rev>"

start "render rejects a bad ENV_PREFIX"
render 'dev.*' "$t/gitops" "$t/cu.yaml"
want_rc 2

start "render needs configupdater"
push_cfg dev-1-aaaaaaa
out=$(PATH="$t/bin" sh "$root/examples/ci/render-newest.sh" "$cfg" dev "$t/gitops" "$t/cu.yaml" 2>&1); rc=$?
want_rc 2
want_out "configupdater not found"
no_log "resolve"

start "render prints the configupdater version on stderr"
push_cfg dev-1-aaaaaaa
stdout=$(PATH="$t/bin:$t/cu" sh "$root/examples/ci/render-newest.sh" "$cfg" dev "$t/gitops" "$t/cu.yaml" 2>"$t/stderr"); rc=$?
out=$(cat "$t/stderr")
want_rc 0
want_out "configupdater v0.1.1 (commit 3f9c1e27a0b4, 2026-12-21T10:00:00Z)"
want_log "configupdater version"
case $stdout in *configupdater*) out=$stdout; bad "the version line is on stdout" ;; esac

start "render goes on when configupdater has no version command"
push_cfg dev-1-aaaaaaa
export STUB_NO_VERSION=1
render dev "$t/gitops" "$t/cu.yaml"
unset STUB_NO_VERSION
want_rc 0
want_out "TAG=dev-1-aaaaaaa"
want_out 'unknown command "version"'
want_log "configupdater version"
want_log "configupdater render"

start "render stops when lint finds problems"
push_cfg dev-1-aaaaaaa
export STUB_LINT_RC=1
render dev "$t/gitops" "$t/cu.yaml"
unset STUB_LINT_RC
want_rc 1
no_log "configupdater render"

start "render alerts calls render-alerts with the rule file and never lint"
push_alerts dev-9-aaaaaaa dev-10-bbbbbbb
render_alerts dev "$t/gitops" "$t/cu.yaml"
want_rc 0
want_out "TAG=dev-10-bbbbbbb"
want_out "SEQ=10"
want_log "configupdater render-alerts --config $t/cu.yaml --gitops $t/gitops --source $alr:dev-10-bbbbbbb --digest $(digest "$alr:dev-10-bbbbbbb") --rule-file $t/rules.yaml "
no_log "configupdater lint"
no_log "configupdater render "
# promtool checks the developer's file, unwrapped, then the rendered one.
calls=$(sed -n -e 's/^\(promtool check rules --lint-fatal\) .*\/\([^/ ]*\)$/\1 \2/p' \
  -e 's/^\(configupdater render-alerts\) .*\/\([^/ ]*\)$/\1 \2/p' "$STUB_REGISTRY/log")
[ "$calls" = "$(printf '%s\n' 'promtool check rules --lint-fatal alert-rules.yaml' 'configupdater render-alerts alert-rules.yaml' 'promtool check rules --lint-fatal rules.yaml')" ] ||
  bad "calls: $calls"

start "render alerts refuses a rule file over 64 KiB before promtool"
mkdir -p "$t/big"
for size in 65536 65537; do
  : >"$STUB_REGISTRY/log"
  awk -v n="$size" 'BEGIN { printf "#"; for (i = 2; i < n; i++) printf "x"; printf "\n" }' >"$t/big/alert-rules.yaml"
  (cd "$t/big" && oras push "$alr:dev-$size-aaaaaaa" alert-rules.yaml:x >/dev/null)
  render_alerts dev "$t/gitops" "$t/cu.yaml"
  if [ "$size" = 65536 ]; then
    want_rc 0
  else
    want_rc 1
    want_out "larger than 65536 bytes"
    no_log "promtool"
  fi
done

start "render alerts stops when promtool rejects the developer's file"
push_alerts dev-1-aaaaaaa
export STUB_PROMTOOL_IN_RC=1
render_alerts dev "$t/gitops" "$t/cu.yaml"
unset STUB_PROMTOOL_IN_RC
want_rc 1
no_log "configupdater render-alerts"

start "render alerts fails when promtool rejects the rendered file"
push_alerts dev-1-aaaaaaa
export STUB_PROMTOOL_OUT_RC=1
render_alerts dev "$t/gitops" "$t/cu.yaml"
unset STUB_PROMTOOL_OUT_RC
want_rc 1
want_log "configupdater render-alerts"
case $out in *TAG=*) bad "printed TAG= after promtool failed" ;; esac

start "render alerts needs promtool"
push_alerts dev-1-aaaaaaa
mkdir -p "$t/cu-only" && ln -sf "$t/cu/configupdater" "$t/cu-only/configupdater"
out=$(PATH="$t/bin:$t/cu-only" RENDER_KIND=alerts RULE_FILE="$t/rules.yaml" sh "$root/examples/ci/render-newest.sh" "$alr" dev "$t/gitops" "$t/cu.yaml" 2>&1); rc=$?
want_rc 2
want_out "promtool not found"
no_log "repo-tags"

start "render alerts needs alert-rules.yaml in the artifact"
mkdir -p "$t/src" && echo 'kind: AppConfig' >"$t/src/app-config.yaml"
(cd "$t/src" && oras push "$alr:dev-1-aaaaaaa" app-config.yaml:x >/dev/null)
render_alerts dev "$t/gitops" "$t/cu.yaml"
want_rc 1
want_out "has no regular file alert-rules.yaml"
no_log "configupdater render"

start "render rejects an unknown RENDER_KIND"
push_cfg dev-1-aaaaaaa
out=$(PATH="$t/bin:$t/cu" RENDER_KIND=alert sh "$root/examples/ci/render-newest.sh" "$cfg" dev "$t/gitops" "$t/cu.yaml" 2>&1); rc=$?
want_rc 2
want_out "RENDER_KIND must be config or alerts"
no_log "repo-tags"

start "render alerts needs RULE_FILE"
push_alerts dev-1-aaaaaaa
out=$(PATH="$t/bin:$t/cu" RENDER_KIND=alerts sh "$root/examples/ci/render-newest.sh" "$alr" dev "$t/gitops" "$t/cu.yaml" 2>&1); rc=$?
want_rc 2
want_out "set RULE_FILE"
no_log "repo-tags"

# publish-oci.sh

start "publish ships tracked files and the rendered app-config only"
checkout
rendered v1
echo 'machine git.example.com password x' >"$g/.netrc"
echo 'machine git.example.com password x' >"$g/dev/.netrc"
echo 'machine git.example.com password x' >"$g/dev/app-config/.netrc"
echo 'token: x' >"$g/dev/app-config/.secret.yaml"
echo 'notes: x' >"$g/dev/app-config/notes.yaml"
echo 'TOKEN=x' >"$g/.env"
mkdir "$g/.docker" && echo '{}' >"$g/.docker/config.json"
echo 'kind: Edited' >"$g/base/deployment.yaml"
publish "$g" 1 "$(headrev)"
want_rc 0
want_out "TAG=dev-1-$(headrev)"
files=$(pulled "$pub:dev")
[ "$files" = "$(printf '%s\n' ./.gitignore ./base/deployment.yaml ./dev/app-config/app.patch.yaml ./dev/app-config/kustomization.yaml)" ] ||
  bad "published files: $files"
[ "$(cat "$t/pull/base/deployment.yaml")" = 'kind: Deployment' ] || bad "an uncommitted edit outside app-config was published"
[ "$(cat "$t/pull/dev/app-config/app.patch.yaml")" = 'value: v1' ] || bad "the rendered patch wasn't published"
[ "$(digest "$pub:dev")" = "$(digest "$pub:dev-1-$(headrev)")" ] || bad "dev doesn't point to dev-1-$(headrev)"
want_log "push --format go-template={{.digest}} $pub:dev-1-$(headrev)"

start "publish pushes nothing when the tree is unchanged"
checkout; rendered v1
publish "$g" 1 "$(headrev)"
: >"$STUB_REGISTRY/log"
publish "$g" 2 "$(headrev)"
want_rc 0
want_out "already holds this tree; nothing pushed"
no_log "push"; no_log "tag"

start "publish never moves dev to a lower seq"
checkout; rendered v10
publish "$g" 10 "$(headrev)"
rendered v3
: >"$STUB_REGISTRY/log"
for s in 3 9; do
  publish "$g" "$s" "$(headrev)"
  want_rc 0
  want_out "dev points to dev-10-$(headrev), seq 10 is above $s; nothing pushed"
done
no_log "push"; no_log "tag"

start "publish publishes an equal seq from a new commit"
checkout; rendered v5
publish "$g" 5 "$(headrev)"
echo 'kind: Service' >"$g/base/service.yaml"; commit "$g" service; git -C "$g" push -q origin HEAD:refs/heads/dev
publish "$g" 5 "$(headrev)"
want_rc 0
want_out "TAG=dev-5-$(headrev)"

start "a retried job for an older commit publishes nothing"
checkout; rendered v5
old=$(headrev)
echo 'kind: Service' >"$g/base/service.yaml"; commit "$g" service; git -C "$g" push -q origin HEAD:refs/heads/dev
publish "$g" 5 "$(headrev)"
git -C "$g" checkout -q -f "$old" && rendered v5
: >"$STUB_REGISTRY/log"
publish "$g" 5 "$old"
want_rc 0
want_out "not the branch tip, nothing published"
no_log "push"; no_log "tag"

start "publish publishes from a detached HEAD at the branch tip"
checkout; rendered v1
git -C "$g" checkout -q --detach
publish "$g" 1 "$(headrev)"
want_rc 0
want_out "TAG=dev-1-$(headrev)"

start "publish refuses a merge request's merge commit"
checkout
git -C "$g" checkout -q -b feature
echo 'kind: Service' >"$g/base/service.yaml"; commit "$g" feature
git -C "$g" checkout -q --detach main
git -C "$g" merge -q --no-ff -m merge feature
rendered v1
publish "$g" 1 "$(headrev)"
want_rc 1
want_out "HEAD isn't on PUBLISH_BRANCH dev; run this job in a branch pipeline (or fetch more history)"
no_log "push"

start "publish rejects a REVISION other than HEAD"
checkout; rendered v1
publish "$g" 1 abcdef0
want_rc 2
want_out "REVISION abcdef0 isn't HEAD"

start "publish needs PUBLISH_BRANCH in git mode"
checkout; rendered v1
out=$(PATH="$t/bin" sh "$root/examples/ci/publish-oci.sh" "$g" "$pub" dev 1 "$(headrev)" 2>&1); rc=$?
want_rc 2
want_out "set PUBLISH_BRANCH"

start "publish refuses a directory without Git"
mkdir -p "$t/plain-$n/.git" "$t/plain-$n/dev"
echo x >"$t/plain-$n/.netrc"; echo x >"$t/plain-$n/.git/HEAD"; echo x >"$t/plain-$n/dev/a.yaml"
publish "$t/plain-$n" 1 abcdef0
want_rc 2
want_out "PUBLISH_WITHOUT_GIT=1"
out=$(PATH="$t/bin" PUBLISH_WITHOUT_GIT=1 sh "$root/examples/ci/publish-oci.sh" "$t/plain-$n" "$pub" dev 1 abcdef0 2>&1); rc=$?
want_rc 0
files=$(pulled "$pub:dev")
[ "$files" = "$(printf '%s\n' ./.netrc ./dev/a.yaml)" ] || bad "PUBLISH_WITHOUT_GIT published: $files"

start "publish fails when dev names no immutable tag"
checkout; rendered v1
mkdir -p "$t/other$n" && echo x >"$t/other$n/x" && (cd "$t/other$n" && oras push "$pub:dev" .:x >/dev/null)
publish "$g" 1 "$(headrev)"
want_rc 1
want_out "no dev-<seq>-<rev> tag names"
no_log "push --format"

start "publish fails when another job moves dev meanwhile"
checkout; rendered v1
publish "$g" 1 "$(headrev)"
echo "cd '$t/other$n' && PATH='$t/bin' oras push $pub:dev .:x >/dev/null" >"$STUB_REGISTRY/hook-push"
mkdir -p "$t/other$n" && echo x >"$t/other$n/x"
rendered v2
publish "$g" 2 "$(headrev)"
want_rc 1
want_out "another job published; retry"

start "publish fails when another job creates dev meanwhile"
checkout; rendered v1
echo "PATH='$t/bin' oras tag $pub:dev-1-$(headrev) dev >/dev/null" >"$STUB_REGISTRY/hook-push"
publish "$g" 1 "$(headrev)"
want_rc 1
want_out "another job published; retry"

start "a not-found listing with an existing dev is an error"
checkout; rendered v1
publish "$g" 1 "$(headrev)"
rendered v2
: >"$STUB_REGISTRY/log"
export STUB_TAGS_ERROR="Error response from registry: repository not found"
publish "$g" 2 "$(headrev)"
unset STUB_TAGS_ERROR
want_rc 2
no_log "push --format"

start "a not-found listing with no dev is an empty repository"
checkout; rendered v1
export STUB_TAGS_ERROR="Error response from registry: repository not found"
publish "$g" 1 "$(headrev)"
unset STUB_TAGS_ERROR
want_rc 0
want_out "TAG=dev-1-$(headrev)"

start "publish finishes a run that pushed but didn't move dev"
checkout; rendered v1
publish "$g" 1 "$(headrev)"
rendered v2
# The tree an interrupted run pushed: the checkout without .git.
rm -rf "$t/stage$n" && cp -R "$g" "$t/stage$n" && rm -rf "$t/stage$n/.git"
(cd "$t/stage$n" && oras push "$pub:dev-2-$(headrev)" .:x >/dev/null)
publish "$g" 2 "$(headrev)"
want_rc 0
want_out "exists with this tree"
[ "$(digest "$pub:dev")" = "$(digest "$pub:dev-2-$(headrev)")" ] || bad "dev doesn't point to dev-2-$(headrev)"

start "publish never overwrites an immutable tag with another tree"
checkout; rendered v1
publish "$g" 1 "$(headrev)"
mkdir -p "$t/other$n" && echo x >"$t/other$n/x" && (cd "$t/other$n" && oras push "$pub:dev-2-$(headrev)" .:x >/dev/null)
rendered v2
publish "$g" 2 "$(headrev)"
want_rc 1
want_out "exists and holds another tree"

# cu_alerts PATH writes the ConfigUpdater file with spec.alerts.path PATH,
# or with no spec.alerts when PATH is empty. Other path, name and namespace
# keys try to mislead the reader.
cu_alerts() {
  mkdir -p "$g/configupdater"
  printf '%s\n' 'apiVersion: configupdater.ngdmquannn.github.io/v1alpha1' 'kind: ConfigUpdater' 'metadata:' \
    '  name: shop-api-prod' '  namespace: configupdater-system' 'spec:' '  environment: prod' '  targets:' \
    '    - path: prod' '      name: elsewhere' >"$g/configupdater/prod.yaml"
  [ -z "$1" ] || printf '%s\n' '  alerts:' '    # render-alerts writes <path>/app-alerts/.' "    path: \"$1\"" \
    '    namespace: shop-api' '    notes: |' '      path: elsewhere' '    environments: [dev, prod]' '    rule:' \
    '      name: shop-api-alerts' "      namespace: 'monitoring' # the rule selector's namespace" \
    '      labels:' '        name: elsewhere' >>"$g/configupdater/prod.yaml"
}
# alerts_dir DIR [VALUE] writes what render-alerts writes into
# DIR/app-alerts; VALUE goes into an expression.
alerts_dir() {
  mkdir -p "$g/$1/app-alerts"
  header=$(printf '%s\n' '# Code generated by configupdater. DO NOT EDIT.' "# source: $alr:release-7-abcdef0" \
    "# digest: $dig" '# configupdater: configupdater-system/shop-api-prod (environment: prod)')
  printf '%s\n' "$header" 'apiVersion: kustomize.config.k8s.io/v1beta1' 'kind: Kustomization' 'resources:' \
    '  - prometheusrule.yaml' >"$g/$1/app-alerts/kustomization.yaml"
  printf '%s\n' "$header" '# skipped in prod: ApiSlowerThanBaseline, api:latency_p95' \
    'apiVersion: monitoring.coreos.com/v1' 'kind: PrometheusRule' 'metadata:' '  name: shop-api-alerts' \
    '  namespace: monitoring' '  labels:' '    release: kube-prometheus-stack' 'spec:' '  groups:' \
    '    - name: api-alerts' '      rules:' '        - alert: ApiErrorRateHigh' '          expr: |-' \
    '            (' "            up{v=\"${2-}\"} == 0" '            ) and on (namespace) label_replace(vector(1), "namespace", "shop-api", "", "")' \
    >"$g/$1/app-alerts/prometheusrule.yaml"
}
# edit FILE SED-SCRIPT edits FILE in place.
edit() { sed "$2" "$1" >"$1.new" && mv "$1.new" "$1"; }

# propose-mr.sh

dig=sha256:$(printf '%064d' 7)
# mr_checkout is checkout with an origin that logs push options, as GitLab
# reads them, to $STUB_REGISTRY/log.
mr_checkout() {
  checkout
  git -C "$g.origin" config receive.advertisePushOptions true
  cat >"$g.origin/hooks/pre-receive" <<'EOF'
#!/bin/sh
cat >/dev/null
i=0
while [ "$i" -lt "${GIT_PUSH_OPTION_COUNT:-0}" ]; do
  eval "o=\$GIT_PUSH_OPTION_$i"
  printf 'push-option %s\n' "$o" >>"$STUB_REGISTRY/log"
  i=$((i + 1))
done
EOF
  chmod +x "$g.origin/hooks/pre-receive"
  cu_alerts dev; commit "$g" cu; git -C "$g" push -q origin HEAD:refs/heads/dev
}
# propose KIND NAME TAG runs propose-mr.sh on $g against branch dev.
propose() {
  src=$cfg; [ "$1" = config ] || src=$alr
  out=$(PATH="${PROPOSE_PATH:-$t/bin}" PUBLISH_BRANCH=dev CU_FILE=configupdater/prod.yaml \
    sh "$root/examples/ci/propose-mr.sh" "$1" "$g" "$2" "$src" "$3" "$dig" 2>&1)
  rc=$?
}
# rendered_alerts VALUE writes what render-alerts would, uncommitted.
rendered_alerts() { alerts_dir dev "$1"; }
proposed() { git -C "$g.origin" log -1 --format=%s "refs/heads/$1" 2>/dev/null; }
# shellcheck disable=SC2016
proposed_files() { git -C "$g.origin" diff --name-only dev "refs/heads/$1" 2>/dev/null | sed -n 'H;${x;s/\n/ /g;s/^ //;p;}'; }

start "propose config opens a merge request from configupdater/<name>"
mr_checkout; rendered v1
echo 'notes: x' >"$g/dev/app-config/notes.yaml"
echo 'kind: Edited' >"$g/base/deployment.yaml"
propose config shop-api-prod release-7-abcdef0
want_rc 0
[ "$(proposed configupdater/shop-api-prod)" = "config(shop-api-prod): release-7-abcdef0" ] || bad "proposed: $(proposed configupdater/shop-api-prod)"
f=$(proposed_files configupdater/shop-api-prod)
[ "$f" = "dev/app-config/app.patch.yaml dev/app-config/kustomization.yaml" ] || bad "proposed files: $f"
want_log "push-option merge_request.create"
want_log "push-option merge_request.target=dev"
want_log "push-option merge_request.title=config(shop-api-prod): release-7-abcdef0"
want_log "push-option merge_request.description=AppConfig: \`$cfg:release-7-abcdef0\`\\nDigest: \`$dig\`\\nGitOps commit: $(git -C "$g" rev-parse HEAD)\\n\\nChanged directories:\\n\\n- \`dev/app-config\`"
want_log "push-option merge_request.remove_source_branch"
no_log "push-option merge_request.merge_when_pipeline_succeeds"

start "propose alerts proposes app-alerts only, with generated text"
mr_checkout; rendered v1; rendered_alerts a1
propose alerts shop-api-prod release-7-abcdef0
want_rc 0
[ "$(proposed configupdater-alerts/shop-api-prod)" = "alerts(shop-api-prod): release-7-abcdef0" ] || bad "proposed: $(proposed configupdater-alerts/shop-api-prod)"
f=$(proposed_files configupdater-alerts/shop-api-prod)
[ "$f" = "dev/app-alerts/kustomization.yaml dev/app-alerts/prometheusrule.yaml" ] || bad "proposed files: $f"
want_log "push-option merge_request.title=alerts(shop-api-prod): release-7-abcdef0"
want_log "push-option merge_request.description=Alert rules: \`$alr:release-7-abcdef0\`"
case $(cat "$STUB_REGISTRY/log") in *ApiErrorRateHigh*) bad "the merge request text holds a rule name" ;; esac

start "propose alerts with only app-config changes proposes nothing"
mr_checkout; rendered v1
propose alerts shop-api-prod release-7-abcdef0
want_rc 0
want_out "nothing proposed"
no_log "push-option"
[ -z "$(proposed configupdater-alerts/shop-api-prod)" ] || bad "a branch was pushed"

start "propose alerts refuses a file that isn't a regular file"
mr_checkout; rendered_alerts a1
rm "$g/dev/app-alerts/prometheusrule.yaml" && ln -s ../../base/deployment.yaml "$g/dev/app-alerts/prometheusrule.yaml"
propose alerts shop-api-prod release-7-abcdef0
want_rc 1
want_out "dev/app-alerts/prometheusrule.yaml"
[ -z "$(proposed configupdater-alerts/shop-api-prod)" ] || bad "a branch was pushed"

start "a retried propose job for an older commit proposes nothing"
mr_checkout; old=$(git -C "$g" rev-parse HEAD)
echo 'kind: Service' >"$g/base/service.yaml"; commit "$g" service; git -C "$g" push -q origin HEAD:refs/heads/dev
git -C "$g" checkout -q -f "$old" && rendered_alerts a1
propose alerts shop-api-prod release-7-abcdef0
want_rc 0
want_out "not the branch tip, nothing proposed"
no_log "push-option"

start "propose never replaces a newer tag, and replaces an older one"
mr_checkout; rendered_alerts a9
propose alerts shop-api-prod release-9-abcdef0
rendered_alerts a8
: >"$STUB_REGISTRY/log"
propose alerts shop-api-prod release-8-abcdef0
want_rc 0
want_out "newer tag already proposed"
no_log "push-option"
rendered_alerts a10
propose alerts shop-api-prod release-10-abcdef0
want_rc 0
[ "$(proposed configupdater-alerts/shop-api-prod)" = "alerts(shop-api-prod): release-10-abcdef0" ] || bad "proposed: $(proposed configupdater-alerts/shop-api-prod)"

start "propose pushes nothing when the branch holds this tree"
mr_checkout; rendered_alerts a1
propose alerts shop-api-prod release-7-abcdef0
: >"$STUB_REGISTRY/log"
propose alerts shop-api-prod release-8-abcdef0
want_rc 0
want_out "already holds this tree; nothing pushed"
no_log "push-option"

start "propose alerts refuses to delete a rendered file"
mr_checkout; rendered_alerts a1; commit "$g" rendered; git -C "$g" push -q origin HEAD:refs/heads/dev
rm "$g/dev/app-alerts/prometheusrule.yaml"
propose alerts shop-api-prod release-7-abcdef0
want_rc 1
want_out "refusing to propose changes outside the files the renderer writes"
want_out "dev/app-alerts/prometheusrule.yaml"
no_log "push-option"

start "propose config deletes a stale patch but never kustomization.yaml"
mr_checkout; rendered v1; commit "$g" rendered; git -C "$g" push -q origin HEAD:refs/heads/dev
rm "$g/dev/app-config/app.patch.yaml"
propose config shop-api-prod release-7-abcdef0
want_rc 0
[ "$(proposed_files configupdater/shop-api-prod)" = "dev/app-config/app.patch.yaml" ] || bad "proposed files: $(proposed_files configupdater/shop-api-prod)"
rm "$g/dev/app-config/kustomization.yaml"
propose config shop-api-prod release-8-abcdef0
want_rc 1
want_out "dev/app-config/kustomization.yaml"

start "propose alerts runs the alerts-mr-check checks"
mr_checkout; rendered_alerts a1
edit "$g/dev/app-alerts/prometheusrule.yaml" 's/^  namespace: monitoring$/  namespace: kube-system/'
propose alerts shop-api-prod release-7-abcdef0
want_rc 1
want_out "dev/app-alerts/prometheusrule.yaml isn't what render-alerts writes"
no_log "push-option"

start "propose alerts needs CU_FILE"
mr_checkout; rendered_alerts a1
out=$(PATH="$t/bin" PUBLISH_BRANCH=dev sh "$root/examples/ci/propose-mr.sh" alerts "$g" shop-api-prod "$alr" release-7-abcdef0 "$dig" 2>&1); rc=$?
want_rc 2
want_out "CU_FILE"

start "propose never overwrites a branch that moved after it looked"
mr_checkout; rendered_alerts a7
propose alerts shop-api-prod release-7-abcdef0
other=$(git -C "$g.origin" rev-parse dev)
# A git that moves the branch on origin just before the push, as another
# job would: --force-with-lease then refuses.
mkdir "$t/race-$n"
for tool in "$t/bin"/*; do [ "${tool##*/}" = git ] || ln -s "$tool" "$t/race-$n/${tool##*/}"; done
cat >"$t/race-$n/git" <<EOF
#!/bin/sh
case " \$* " in *" push "*) "$(command -v git)" -C "$g.origin" update-ref refs/heads/configupdater-alerts/shop-api-prod $other ;; esac
exec "$(command -v git)" "\$@"
EOF
chmod +x "$t/race-$n/git"
rendered_alerts a8
PROPOSE_PATH=$t/race-$n
propose alerts shop-api-prod release-8-abcdef0
unset PROPOSE_PATH
want_rc 2
[ "$(git -C "$g.origin" rev-parse configupdater-alerts/shop-api-prod)" = "$other" ] || bad "the push overwrote the moved branch"

# api SKIP_OK SUCCEEDS writes the project settings the curl stub returns.
api() {
  printf '{"id":42,"description":"x\\",\\"only_allow_merge_if_pipeline_succeeds\\":true","only_allow_merge_if_pipeline_succeeds":%s,\n"allow_merge_on_skipped_pipeline":%s,"name":"gitops"}' \
    "$2" "$1" >"$STUB_REGISTRY/api.json"
}
export CI_API_V4_URL=https://git.example.com/api/v4 GITOPS_PROJECT_ID=42 GITOPS_API_TOKEN=api-secret

start "AUTO_MERGE is for alert merge requests only"
mr_checkout; rendered v1; api false true
export AUTO_MERGE=1
propose config shop-api-prod release-7-abcdef0
unset AUTO_MERGE
want_rc 2
want_out "AUTO_MERGE"
no_log "push-option"; no_log "curl"

start "AUTO_MERGE=1 merges alerts once the pipeline succeeds"
mr_checkout; rendered_alerts a1; api false true
export AUTO_MERGE=1
propose alerts shop-api-prod release-7-abcdef0
unset AUTO_MERGE
want_rc 0
want_log "curl -fsS --max-time 30 --retry 3 --proto =https -H @"
want_log "curl-header PRIVATE-TOKEN: api-secret"
want_log "push-option merge_request.merge_when_pipeline_succeeds"
case $(cat "$STUB_REGISTRY/log") in *" https://git.example.com/api/v4/projects/42"*) ;; *) bad "no call to the project API" ;; esac
case $(sed -n '/^curl /p' "$STUB_REGISTRY/log") in *api-secret*) bad "the token is in curl's arguments" ;; esac

start "AUTO_MERGE_OPTION names the push option"
mr_checkout; rendered_alerts a1; api false true
export AUTO_MERGE=1 AUTO_MERGE_OPTION=merge_request.auto_merge
propose alerts shop-api-prod release-7-abcdef0
want_rc 0
want_log "push-option merge_request.auto_merge"
no_log "push-option merge_request.merge_when_pipeline_succeeds"
export AUTO_MERGE_OPTION=merge_request.title=x
propose alerts shop-api-prod release-8-abcdef0
want_rc 2
unset AUTO_MERGE AUTO_MERGE_OPTION

start "AUTO_MERGE refuses a project where a merge can skip the pipeline"
for settings in "false false" "true true" "true false"; do
  mr_checkout; rendered_alerts a1
  # shellcheck disable=SC2086
  api $settings
  : >"$STUB_REGISTRY/log"
  export AUTO_MERGE=1
  propose alerts shop-api-prod release-7-abcdef0
  unset AUTO_MERGE
  want_rc 1
  want_out "Pipelines must succeed"
  no_log "push-option"
  [ -z "$(proposed configupdater-alerts/shop-api-prod)" ] || bad "a branch was pushed"
  n=$((n + 1)); rm -rf "$g" "$g.origin"
done

start "AUTO_MERGE stops when the API can't be read"
mr_checkout; rendered_alerts a1
export AUTO_MERGE=1
propose alerts shop-api-prod release-7-abcdef0
unset AUTO_MERGE
want_rc 2
no_log "push-option"

start "AUTO_MERGE=0 is off"
mr_checkout; rendered_alerts a1
export AUTO_MERGE=0
propose alerts shop-api-prod release-7-abcdef0
unset AUTO_MERGE
want_rc 0
no_log "curl"
no_log "push-option merge_request.merge_when_pipeline_succeeds"
want_log "push-option merge_request.create"

start "AUTO_MERGE accepts only 1"
mr_checkout; rendered_alerts a1; api false true
export AUTO_MERGE=yes
propose alerts shop-api-prod release-7-abcdef0
unset AUTO_MERGE
want_rc 2
no_log "push-option"

start "propose rejects bad arguments"
mr_checkout; rendered_alerts a1
propose alert shop-api-prod release-7-abcdef0
want_rc 2
want_out "KIND must be config or alerts"
propose alerts Shop_Api release-7-abcdef0
want_rc 2
propose alerts shop-api-prod release-7
want_rc 2
propose alerts shop-api-prod "release-7-abcdef0
x"
want_rc 2
no_log "push-option"

# check-alerts-mr.sh

# mr_base [PATH] commits the ConfigUpdater file as the merge request's base.
mr_base() { checkout; cu_alerts "${1-monitoring/prod}"; commit "$g" cu; base=$(git -C "$g" rev-parse HEAD); }
check_mr() {
  commit "$g" change
  out=$(PATH="$t/bin" sh "$root/examples/ci/check-alerts-mr.sh" "$g" configupdater/prod.yaml "${1:-$base}" HEAD 2>&1); rc=$?
}

start "alerts-mr-check passes the examples/alerts files render-alerts commits"
checkout
mkdir -p "$g/configupdater" "$g/dev/app-alerts"
cp "$root/examples/alerts/configupdater-dev.yaml" "$g/configupdater/dev.yaml"
commit "$g" cu; base=$(git -C "$g" rev-parse HEAD)
cp "$root/examples/alerts/gitops/dev/app-alerts/kustomization.yaml" \
  "$root/examples/alerts/gitops/dev/app-alerts/prometheusrule.yaml" "$g/dev/app-alerts/"
commit "$g" rendered
out=$(PATH="$t/bin" sh "$root/examples/ci/check-alerts-mr.sh" "$g" configupdater/dev.yaml "$base" HEAD 2>&1); rc=$?
want_rc 0
want_out "changes only dev/app-alerts"

# The Go renderer and these scripts must agree: build configupdater from
# this tree, render examples/alerts with it and propose the result, which
# runs the alerts-mr-check checks, then run alerts-mr-check on the branch.
if [ -z "${go_cache-}" ]; then
  echo "skip: go not found, so the render-alerts round trip doesn't run"
else
  start "propose-mr.sh and alerts-mr-check accept what the built render-alerts writes"
  mr_checkout
  cp "$root/examples/alerts/configupdater-dev.yaml" "$g/configupdater/dev.yaml"
  commit "$g" cu; git -C "$g" push -q origin HEAD:refs/heads/dev
  out=$(cd "$root" && GOCACHE=$go_cache GOMODCACHE=$go_modcache GOPATH=$go_path GOFLAGS=-mod=readonly \
    go build -buildvcs=false -o "$t/go-$n/configupdater" ./cmd/configupdater 2>&1); rc=$?
  want_rc 0
  out=$("$t/go-$n/configupdater" render-alerts --config "$g/configupdater/dev.yaml" --gitops "$g" \
    --source "$alr:dev-12-abcdef12" --digest "$dig" --rule-file "$t/go-$n/rules.yaml" \
    "$root/examples/alerts/alert-rules.yaml" 2>&1); rc=$?
  want_rc 0
  want_out "dev/app-alerts: written"
  out=$(PATH="$t/bin" PUBLISH_BRANCH=dev CU_FILE=configupdater/dev.yaml \
    sh "$root/examples/ci/propose-mr.sh" alerts "$g" api-dev "$alr" dev-12-abcdef12 "$dig" 2>&1); rc=$?
  want_rc 0
  want_out "proposed alerts(api-dev): dev-12-abcdef12"
  out=$(PATH="$t/bin" sh "$root/examples/ci/check-alerts-mr.sh" "$g.origin" configupdater/dev.yaml \
    dev configupdater-alerts/api-dev 2>&1); rc=$?
  want_rc 0
  want_out "changes only dev/app-alerts"
fi

start "alerts-mr-check passes the files render-alerts writes"
mr_base; alerts_dir monitoring/prod
check_mr
want_rc 0
edit "$g/monitoring/prod/app-alerts/prometheusrule.yaml" '/^# skipped in/d'
check_mr
want_rc 0

start "alerts-mr-check passes path . for app-alerts/ at the top"
mr_base .; alerts_dir .
check_mr
want_rc 0
want_out "changes only app-alerts"

start "alerts-mr-check exits 2 on a BASE that isn't a commit"
mr_base; alerts_dir monitoring/prod
check_mr 0000000000000000000000000000000000000000
want_rc 2

start "alerts-mr-check refuses another ConfigUpdater's directory"
mr_base; alerts_dir monitoring/dev
check_mr
want_rc 1
want_out "monitoring/dev/app-alerts/kustomization.yaml"

start "alerts-mr-check reads the path from the base, not the branch"
mr_base; cu_alerts monitoring/dev; alerts_dir monitoring/dev
check_mr
want_rc 1
want_out "configupdater/prod.yaml"
want_out "monitoring/dev/app-alerts/prometheusrule.yaml"

start "alerts-mr-check refuses any other file"
mr_base; alerts_dir monitoring/prod
echo 'kind: Secret' >"$g/base/secret.yaml"
check_mr
want_rc 1
want_out "base/secret.yaml"

start "alerts-mr-check refuses a symlink"
mr_base; alerts_dir monitoring/prod
rm "$g/monitoring/prod/app-alerts/prometheusrule.yaml"
ln -s ../../../base/deployment.yaml "$g/monitoring/prod/app-alerts/prometheusrule.yaml"
check_mr
want_rc 1
want_out "monitoring/prod/app-alerts/prometheusrule.yaml"

# Each edit of a rendered file must fail the check.
k=monitoring/prod/app-alerts/kustomization.yaml r=monitoring/prod/app-alerts/prometheusrule.yaml
for change in \
  "$k|\$a\\
  - ../../base/secret.yaml" \
  "$k|s/^resources:\$/resources: [prometheusrule.yaml]/" \
  "$k|1s/^# Code generated/# Hand written/" \
  "$k|2s/^# source: .*/# source: x y/" \
  "$r|3s/^# digest: .*/# digest: sha256:1/" \
  "$r|5s/^# skipped in prod: .*/# skipped in prod: \$(id)/" \
  "$r|s/^kind: PrometheusRule\$/kind: ConfigMap/" \
  "$r|s/^apiVersion: .*/apiVersion: monitoring.coreos.com\\/v1alpha1/" \
  "$r|s/^  name: shop-api-alerts\$/  name: other/" \
  "$r|/^  name: shop-api-alerts\$/d" \
  "$r|/^  namespace: monitoring\$/d" \
  "$r|s/^  namespace: monitoring\$/  name: shop-api-alerts\\
  namespace: monitoring/" \
  "$r|s/^  namespace: monitoring\$/  namespace: kube-system/" \
  "$r|s/^  labels:\$/  annotations: {}\\
  labels:/" \
  "$r|\$a\\
---\\
apiVersion: v1\\
kind: Secret" \
  "$r|s/^spec:\$/spec: {}/"; do
  start "alerts-mr-check refuses ${change#*|}"
  mr_base; alerts_dir monitoring/prod
  edit "$g/${change%%|*}" "${change#*|}"
  check_mr
  want_rc 1
  want_out "${change%%|*} isn't what render-alerts writes"
done

start "alerts-mr-check needs spec.alerts.path and spec.alerts.rule"
for p in "" "../monitoring" "monitoring/../x"; do
  mr_base "$p"; alerts_dir monitoring/prod
  check_mr
  want_rc 1
  want_out "spec.alerts.path"
  n=$((n + 1))
done
mr_base; edit "$g/configupdater/prod.yaml" '/^      name: shop-api-alerts$/d'; commit "$g" cu; base=$(git -C "$g" rev-parse HEAD)
alerts_dir monitoring/prod
check_mr
want_rc 1
want_out "spec.alerts.rule.name"

# check-bot-mr.sh

# bot_mr USER BRANCH [MAP] runs the guard as the merge request pipeline
# would, with alerts-bot as ALERTS_BOT_USER.
bot_mr() {
  out=$(PATH="$t/bin" sh "$root/examples/ci/check-bot-mr.sh" alerts-bot "$1" "$2" \
    "${3-shop-api-dev=configupdater/dev.yaml shop-api-prod=configupdater/prod.yaml}" 2>&1)
  rc=$?
}

start "the bot guard lets other users' merge requests through"
bot_mr developer feature/x
want_rc 0
bot_mr developer configupdater-alerts/anything
want_rc 0

start "the bot guard passes the alerts bot on a known alerts branch"
bot_mr alerts-bot configupdater-alerts/shop-api-prod
want_rc 0
want_out "configupdater/prod.yaml"

start "the bot guard fails the alerts bot anywhere else"
for b in feature/x configupdater/shop-api-prod configupdater-alerts/shop-api configupdater-alerts/other \
  configupdater-alerts/shop-api-prod/x configupdater-alerts/ main; do
  bot_mr alerts-bot "$b"
  want_rc 1
  want_out "alerts bot"
done
bot_mr alerts-bot configupdater-alerts/shop-api-prod "shop-api-prod-2=configupdater/prod.yaml"
want_rc 1

start "the bot guard needs ALERTS_BOT_USER"
out=$(PATH="$t/bin" sh "$root/examples/ci/check-bot-mr.sh" "" developer feature/x "shop-api-prod=configupdater/prod.yaml" 2>&1); rc=$?
want_rc 2
want_out "ALERTS_BOT_USER"

[ "$failed" = 0 ] && echo "ok: $n script tests"
exit "$failed"
