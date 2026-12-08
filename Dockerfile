# Copyright (c) 2023 Intel
# Copyright (c) 2024 IOTech Ltd
# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0
#
# Based on EdgeX device-sdk-go example/cmd/device-simple/Dockerfile and
# modified for NereidRobot.
#
# EdgeX style multi-stage build for device-robot. The Go binary is statically
# built with CGO_ENABLED=0; the runtime image carries only the EdgeX standard
# dumb-init entrypoint wrapper. Robot transport clients must stay pure Go (no
# cgo) so the same Dockerfile keeps working across linux/amd64 and
# linux/arm64.

# BASE/RUNTIME_BASE are overridable for private registries that mirror only a
# subset of tags; both defaults are pinned for reproducible builds.
ARG BASE=golang:1.27.3-alpine3.24
ARG RUNTIME_BASE=alpine:3.24.4
FROM --platform=${BUILDPLATFORM} ${BASE} AS builder

ARG TARGETOS
ARG TARGETARCH
ARG ALPINE_PKG_BASE="make git openssh-client"
ARG ALPINE_PKG_EXTRA=""
ARG ADD_BUILD_TAGS=""
# Go module proxy for air-gapped or regional build networks (treaty §17);
# empty makes the toolchain use its pristine upstream default proxy.
ARG GOPROXY=""
# Optional Alpine package mirror URL without a trailing slash. Empty keeps
# the upstream dl-cdn.alpinelinux.org repository.
ARG ALPINE_MIRROR=""

# set the working directory
WORKDIR /device-robot
ENV GOPROXY=${GOPROXY}

# Install our build time packages.
RUN if [ -n "${ALPINE_MIRROR}" ]; then \
      sed -i "s|https*://dl-cdn.alpinelinux.org|${ALPINE_MIRROR}|g" /etc/apk/repositories; \
    fi \
 && apk add --update --no-cache ${ALPINE_PKG_BASE} ${ALPINE_PKG_EXTRA}

COPY go.mod go.sum ./
RUN go mod download all

COPY . .
# To run tests in the build container:
#   docker build --build-arg 'MAKE=build test' .
# Default is the rolling dev channel; the release workflow injects bare
# SemVer (0.0.1) derived from the v-prefixed git tag. "make -e" lets this
# environment value override the Makefile's tag-sourced VERSION derivation,
# which itself falls back to 0.0.0-dev because .git is not in the build
# context (.dockerignore).
ARG VERSION=0.0.0-dev
ARG MAKE="make -e ADD_BUILD_TAGS=$ADD_BUILD_TAGS build"
# Build with the native Go toolchain and cross-compile the static target binary;
# only the runtime stage needs the target architecture. Pin the musl interpreter
# explicitly because Go cannot discover another architecture's loader on the
# build host and would otherwise embed the glibc path for an arm64 PIE binary.
RUN GOOS=${TARGETOS:-$(go env GOOS)} GOARCH=${TARGETARCH:-$(go env GOARCH)} VERSION=${VERSION} $MAKE \
    ELF_INTERPRETER=$(case "${TARGETARCH}" in \
      amd64) printf '%s' /lib/ld-musl-x86_64.so.1 ;; \
      arm64) printf '%s' /lib/ld-musl-aarch64.so.1 ;; \
    esac)

FROM ${RUNTIME_BASE}

ARG TARGETARCH
ARG ALPINE_MIRROR=""
ARG VERSION=0.0.0-dev
ARG GIT_SHA=unknown
ARG BUILD_DATE=""

LABEL license='SPDX-License-Identifier: Apache-2.0' \
  copyright='Copyright (c) 2026: NereidAI' \
  org.opencontainers.image.title='nereidrobot' \
  org.opencontainers.image.description='EdgeX device service connecting ROS 2 robots through a transport-neutral connector abstraction' \
  org.opencontainers.image.vendor='NereidAI' \
  org.opencontainers.image.licenses='Apache-2.0' \
  org.opencontainers.image.version="${VERSION}" \
  org.opencontainers.image.revision="${GIT_SHA}" \
  org.opencontainers.image.created="${BUILD_DATE}" \
  org.opencontainers.image.source='https://github.com/NereidAI/NereidRobot' \
  org.opencontainers.image.url='https://github.com/NereidAI/NereidRobot' \
  org.opencontainers.image.documentation='https://github.com/NereidAI/NereidRobot#readme' \
  org.opencontainers.image.authors='NereidAI (https://github.com/NereidAI)'

# dumb-init is the EdgeX standard entrypoint wrapper. Upgrade installed
# packages to avoid CVEs.
RUN if [ -n "${ALPINE_MIRROR}" ]; then \
      sed -i "s|https*://dl-cdn.alpinelinux.org|${ALPINE_MIRROR}|g" /etc/apk/repositories; \
    fi \
 && apk add --update --no-cache dumb-init \
 && apk --no-cache upgrade

WORKDIR /
COPY --from=builder /device-robot/LICENSE /licenses/
COPY --from=builder /device-robot/NOTICE /licenses/
# Entrypoint maps the stable zenoh-bridge name to the runtime default-route
# gateway, so no subnet-specific address is baked into the image or devices.
COPY --from=builder /device-robot/deploy/robot/device-robot-entrypoint.sh /usr/local/bin/
RUN chmod +x /usr/local/bin/device-robot-entrypoint.sh
COPY --from=builder /device-robot/cmd /

# 59993 is the provisional service port (pending EdgeX TSC assignment).
EXPOSE 59993

ENTRYPOINT ["/usr/local/bin/device-robot-entrypoint.sh"]
CMD ["-cp=keeper.http://edgex-core-keeper:59890", "--registry"]
