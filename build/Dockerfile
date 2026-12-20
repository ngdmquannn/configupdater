# The configupdater CLI image, ghcr.io/ngdmquannn/configupdater. goreleaser
# builds it from the Linux binaries it has already built (dockers_v2 in
# .goreleaser.yaml) and puts each one under `<os>/<arch>/` in the build
# context, next to LICENSE.
#
# Alpine packages, not distroless, because a GitLab job that uses this image
# runs its script with /bin/sh. The root filesystem is installed from the
# Alpine 3.25 package repository instead of taken from the alpine image, so
# a security fix ships as soon as Alpine publishes the package, before a new
# alpine image does.

# Package names without versions: each build gets the newest version in the
# Alpine 3.25 repository, which keeps only the newest one, so an exact pin
# would fail a release build as soon as Alpine published a fix. The scans in
# CI and on the release tag check what a build resolved, and the image lists
# it in /usr/share/doc/configupdater/alpine-packages; the release's SBOM
# attestation has it too. alpine-release, and alpine-keys, which it needs,
# are there for scanners: Trivy and Grype find the packages through
# /etc/alpine-release and /lib/apk/db.
ARG ALPINE_PACKAGES="alpine-baselayout-data alpine-keys alpine-release busybox busybox-binsh ca-certificates-bundle musl"

# This stage runs on the build platform and installs the packages for the
# target one, so the arm64 image builds on an amd64 runner without QEMU.
# --no-scripts, because the build platform can't run the target's busybox.
# nosemgrep: avoid-platform-with-from -- the build platform on purpose, so the arm64 image needs no QEMU
FROM --platform=$BUILDPLATFORM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc AS rootfs
ARG ALPINE_PACKAGES
ARG TARGETARCH
# After the packages, do what busybox's install script would: link every
# applet to /bin/busybox. busybox-binsh already holds /bin/sh. Besides the
# shell, a GitLab job's script calls mkdir, rm, chmod, cat, touch, find,
# sed, sort, cut, awk, mv and hostname, and the job's own lines may call
# more. /tmp is for those lines too; configupdater doesn't use it.
RUN set -eu; \
    case "$TARGETARCH" in \
      amd64) arch=x86_64 ;; \
      arm64) arch=aarch64 ;; \
      *) echo "unsupported TARGETARCH $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    apk add --root /out --arch "$arch" --initdb --no-cache --no-scripts \
      --keys-dir "/usr/share/apk/keys/$arch" \
      --repositories-file /etc/apk/repositories \
      $ALPINE_PACKAGES; \
    while read -r applet; do \
      if [ -e "/out/$applet" ] || [ -L "/out/$applet" ]; then continue; fi; \
      mkdir -p "/out/${applet%/*}"; \
      ln -s /bin/busybox "/out/$applet"; \
    done < /out/etc/busybox-paths.d/busybox; \
    test "$(readlink /out/bin/sh)" = /bin/busybox; \
    mkdir -p -m 1777 /out/tmp; \
    mkdir -p /out/usr/share/doc/configupdater; \
    apk --root /out info -v | sort >/out/usr/share/doc/configupdater/alpine-packages; \
    cat /out/usr/share/doc/configupdater/alpine-packages

FROM scratch
ARG ALPINE_PACKAGES
COPY --from=rootfs /out /

ARG TARGETPLATFORM
COPY ${TARGETPLATFORM}/configupdater /usr/bin/configupdater
COPY LICENSE /usr/share/doc/configupdater/LICENSE

# The same PATH as the alpine image; scratch sets none.
ENV PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
# The package names; the versions this build resolved are in
# /usr/share/doc/configupdater/alpine-packages.
LABEL io.github.ngdmquannn.configupdater.alpine-packages="${ALPINE_PACKAGES}"

# A numeric user, so no passwd entry is needed. The binary stays owned by
# root, so the user can't replace it.
USER 65532:65532

# `docker run IMAGE version` runs `configupdater version`. A GitLab job that
# uses the image must reset it with `entrypoint: [""]`, or the runner can't
# start the job's shell.
ENTRYPOINT ["/usr/bin/configupdater"]
