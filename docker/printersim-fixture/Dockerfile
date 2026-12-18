# syntax=docker/dockerfile:1

# The image of the simulated printers in the Fractal test tree: tools/printersim
# from this checkout, on the runtime base the server image uses.
#
# Built with the repository root as its context, as docker/server/Dockerfile is,
# because the simulator is a command of the root module. The golang tag comes
# from ARG GO_VERSION and the digest is the race image's, which
# scripts/check-go-version.sh holds to the release go.mod pins.
#
# Go's module and build caches are BuildKit cache mounts, kept between builds on
# the machine that builds. Neither is in the image, and BuildKit may empty one
# at any time; the step then fetches or compiles everything.
ARG GO_VERSION=1.27.5
FROM golang:${GO_VERSION}-trixie@sha256:523e75d7317f946a01ec5c2be132f9b54a7440a23c82cc1c05410652921e8001 AS builder
WORKDIR /src
COPY go.mod go.sum ./
# The nested sdk module is resolved through a local replace in go.mod, so its
# manifest has to be there before `go mod download`, as in the server image.
COPY sdk/go.mod ./sdk/
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . ./
RUN --mount=type=cache,target=/root/.cache/go-build --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=0 go build -trimpath -o /printersim ./tools/printersim

# Digest-pinned to the base the server image runs on.
FROM debian:trixie-slim@sha256:3a39a0592364683e6bab97937b72cad5a8fa6dcbbee90edb3bb48c7f8e94f258
COPY --from=builder /printersim /printersim
# Where a printer started with `-state /state` keeps its token. An empty volume
# mounted here takes the owner of this directory, so the simulator can write
# in it.
RUN install -d -o 10001 -g 10001 /state
USER 10001:10001
ENTRYPOINT ["/printersim"]
