# Image pins for the release, in one place Dependabot can update. Nothing
# builds this file. hack/verify.sh pins checks that every copy matches:
#
#   buildkit: the docker-container builder in .github/workflows/ci.yml and
#             release.yml (docker buildx create --driver-opt image=...)
#   sbom:     the SBOM scanner in .goreleaser.yaml (--attest generator=...)
#
# Update a pin here and in those files in the same commit.
FROM moby/buildkit:v0.35.2@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c AS buildkit
FROM docker/buildkit-syft-scanner:1.13.0@sha256:a190379321cf51fba8c284a1834555b55e7bf58d577d574db23370461defc430 AS sbom
