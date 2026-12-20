#!/bin/sh
# Install syft, which goreleaser runs to write the SBOMs, into DEST. The
# Release and CI workflows both call it.
#
#   hack/install-syft.sh DEST
#
# The release is pinned and checked by SHA-256, because the Release job can
# sign with the repository's identity. The archive goes to a temporary
# directory, never the working directory: goreleaser refuses to release from
# a checkout with untracked files. Linux amd64 only, like the runners.
set -eu
SYFT_VERSION=1.57.2
SYFT_SHA256=ad92bd3ec1b94a3df01d4d0aec199afa9c42b72e86da436ff5f837914d32706b

if [ $# -ne 1 ]; then
  echo "usage: install-syft.sh DEST" >&2
  exit 2
fi
dest=$1
archive="syft_${SYFT_VERSION}_linux_amd64.tar.gz"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsSL --retry 3 --proto '=https' --tlsv1.2 -o "$tmp/$archive" "https://github.com/anchore/syft/releases/download/v${SYFT_VERSION}/${archive}"
(cd "$tmp" && echo "${SYFT_SHA256}  ${archive}" | sha256sum -c -)
mkdir -p "$dest"
tar -xzf "$tmp/$archive" -C "$dest" syft
