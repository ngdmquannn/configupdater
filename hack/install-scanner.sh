#!/bin/sh
# Install one of the security scanners the CI, Security and Release workflows
# run into DEST:
#
#   hack/install-scanner.sh TOOL DEST
#
#   trivy           DEST/trivy
#   grype           DEST/grype
#   opengrep        DEST/opengrep
#   opengrep-rules  DEST/opengrep-rules, the rulesets the Opengrep job runs
#
# Every download is pinned and checked by SHA-256, like hack/install-syft.sh,
# and the rules by their Git commit. Downloads go to a temporary directory,
# never the working directory. Linux amd64 for the runners, macOS arm64 to
# run the scans locally.
#
# Dependabot can't bump these pins, so bump them by hand. Pick a release at
# least seven days old, like the Dependabot cooldown, and check the vendor's
# keyless signature before you copy its SHA-256. With
# I=https://token.actions.githubusercontent.com:
#
#   cosign verify-blob --certificate-oidc-issuer "$I" \
#     --certificate-identity-regexp '^https://github\.com/aquasecurity/trivy/\.github/workflows/' \
#     --bundle trivy_V_Linux-64bit.tar.gz.sigstore.json trivy_V_Linux-64bit.tar.gz
#   cosign verify-blob --certificate-oidc-issuer "$I" \
#     --certificate-identity-regexp '^https://github\.com/anchore/grype/\.github/workflows/' \
#     --bundle grype_V_checksums.txt.sigstore.json grype_V_checksums.txt
#   cosign verify-blob --certificate-oidc-issuer "$I" \
#     --certificate-identity-regexp '^https://github\.com/opengrep/opengrep/\.github/workflows/' \
#     --certificate opengrep_linux_x86.cert --signature opengrep_linux_x86.sig opengrep_linux_x86
#
# The pinned SHA-256 then fixes the bytes, so the jobs don't check the
# signature again.
set -eu

TRIVY_VERSION=0.77.0
TRIVY_SHA256_linux_amd64=c9504e6ff8184b91e8e7266c84ad8538f76347f1e5488e07cb083855883cd9a6
TRIVY_SHA256_darwin_arm64=83a0ed9b360e31c07b9bdfed3dadea01136f83fbe3b7f6f57112b2aa033783c5
GRYPE_VERSION=0.122.1
GRYPE_SHA256_linux_amd64=f1ba7e2917ee1395618de20a98da0aa7c0fb1788927797651047c50502a37538
GRYPE_SHA256_darwin_arm64=8bbb3c01695d1e954875cf9f7403c5d3cdb652caf763867955fad520e3cd6c00
OPENGREP_VERSION=2.1.0
OPENGREP_SHA256_linux_amd64=d6a68a84c01a3d8ee933f60847decf1b4d0fd7791a26833b32b95922baf28974
OPENGREP_SHA256_darwin_arm64=0beb60121c3f1702c0aee34c0a7ca02599902f16676f54e4a95f317838f19bdd
# The opengrep-rules repository is archived, so this commit is its last.
# Git fetches it by its ID, not a tarball GitHub generates and may change.
OPENGREP_RULES_COMMIT=f1d2b562b414783763fd02a6ed2736eaed622efa
# The rulesets that match the repository: Go, the Dockerfile, Kubernetes
# YAML, the workflows, shell scripts and secrets.
OPENGREP_RULESETS="go dockerfile yaml/kubernetes yaml/github-actions bash generic/secrets"

if [ $# -ne 2 ]; then
  echo "usage: install-scanner.sh trivy|grype|opengrep|opengrep-rules DEST" >&2
  exit 2
fi
tool=$1
dest=$2
case $tool in
  trivy | grype | opengrep | opengrep-rules) ;;
  *) echo "install-scanner.sh: unknown tool $tool" >&2; exit 2 ;;
esac
os=$(uname -s)
arch=$(uname -m)
case $os/$arch in
  Linux/x86_64) platform=linux_amd64 ;;
  Darwin/arm64) platform=darwin_arm64 ;;
  *) echo "install-scanner.sh: unsupported platform $os/$arch" >&2; exit 1 ;;
esac

case $tool/$platform in
  trivy/linux_amd64) file=trivy_${TRIVY_VERSION}_Linux-64bit.tar.gz sha=$TRIVY_SHA256_linux_amd64 ;;
  trivy/darwin_arm64) file=trivy_${TRIVY_VERSION}_macOS-ARM64.tar.gz sha=$TRIVY_SHA256_darwin_arm64 ;;
  grype/linux_amd64) file=grype_${GRYPE_VERSION}_linux_amd64.tar.gz sha=$GRYPE_SHA256_linux_amd64 ;;
  grype/darwin_arm64) file=grype_${GRYPE_VERSION}_darwin_arm64.tar.gz sha=$GRYPE_SHA256_darwin_arm64 ;;
  opengrep/linux_amd64) file=opengrep_linux_x86 sha=$OPENGREP_SHA256_linux_amd64 ;;
  opengrep/darwin_arm64) file=opengrep_osx_arm64 sha=$OPENGREP_SHA256_darwin_arm64 ;;
esac
case $tool in
  trivy) url=https://github.com/aquasecurity/trivy/releases/download/v$TRIVY_VERSION/$file ;;
  grype) url=https://github.com/anchore/grype/releases/download/v$GRYPE_VERSION/$file ;;
  opengrep) url=https://github.com/opengrep/opengrep/releases/download/v$OPENGREP_VERSION/$file ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$dest"

if [ "$tool" = opengrep-rules ]; then
  # HTTPS only, then check that the checkout is the pinned commit.
  repo=$tmp/rules
  git init -q "$repo"
  git -c protocol.allow=never -c protocol.https.allow=always -C "$repo" \
    fetch -q --depth 1 https://github.com/opengrep/opengrep-rules "$OPENGREP_RULES_COMMIT"
  git -C "$repo" checkout -q --detach FETCH_HEAD
  got=$(git -C "$repo" rev-parse HEAD)
  if [ "$got" != "$OPENGREP_RULES_COMMIT" ]; then
    echo "install-scanner.sh: got commit $got, want $OPENGREP_RULES_COMMIT" >&2
    exit 1
  fi
  # Only the rulesets above, without the rule tests: opengrep would load
  # a .test.yaml target as a rule file.
  set --
  for r in $OPENGREP_RULESETS; do set -- "$@" "$r"; done
  rm -rf "$dest/opengrep-rules"
  mkdir "$dest/opengrep-rules"
  tar -cf "$tmp/rules.tar" -C "$repo" --exclude="*.test.*" "$@"
  tar -xf "$tmp/rules.tar" -C "$dest/opengrep-rules"
  exit 0
fi

curl -fsSL --retry 3 --proto '=https' --tlsv1.2 -o "$tmp/$file" "$url"
(cd "$tmp" && echo "${sha}  ${file}" | sha256sum -c -)
case $tool in
  trivy | grype) tar -xzf "$tmp/$file" -C "$dest" "$tool" ;;
  opengrep) cp "$tmp/$file" "$dest/opengrep" && chmod 0755 "$dest/opengrep" ;;
esac
