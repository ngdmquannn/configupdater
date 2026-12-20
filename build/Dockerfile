# The configupdater CLI image, ghcr.io/ngdmquannn/configupdater. goreleaser
# builds it from the Linux binaries it has already built (dockers_v2 in
# .goreleaser.yaml) and puts each one under `<os>/<arch>/` in the build
# context, next to LICENSE.
#
# Alpine, not distroless, because a GitLab job that uses this image runs its
# script with /bin/sh. The Dockerfile has no RUN instruction, so the arm64
# image builds on an amd64 runner without QEMU.
FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc

ARG TARGETPLATFORM
COPY ${TARGETPLATFORM}/configupdater /usr/bin/configupdater
COPY LICENSE /usr/share/doc/configupdater/LICENSE

# A numeric user, so no passwd entry is needed. The binary stays owned by
# root, so the user can't replace it.
USER 65532:65532

# `docker run IMAGE version` runs `configupdater version`. A GitLab job that
# uses the image must reset it with `entrypoint: [""]`, or the runner can't
# start the job's shell.
ENTRYPOINT ["/usr/bin/configupdater"]
