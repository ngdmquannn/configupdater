# The configupdater CLI image, ghcr.io/ngdmquannn/configupdater. goreleaser
# builds it from the linux binaries it has already built (dockers_v2 in
# .goreleaser.yaml) and puts each one under its platform in the context.
#
# Alpine, not a distroless image, so a GitLab job can use it as `image:`:
# the job script needs /bin/sh. The Dockerfile has no RUN instruction, so the
# arm64 image builds on an amd64 runner without QEMU.
FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc

ARG TARGETPLATFORM
COPY ${TARGETPLATFORM}/configupdater /usr/bin/configupdater

# A numeric user, so no passwd entry is needed. The binary stays owned by
# root, so the user can't replace it.
USER 65532:65532

# `docker run IMAGE version` runs configupdater. A GitLab job that uses the
# image must reset it with `entrypoint: [""]`, or the runner can't start the
# job's shell.
ENTRYPOINT ["/usr/bin/configupdater"]
