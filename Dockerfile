# Copyright 2021 The KubeCube Authors. All rights reserved.
# Use of this source code is governed by the MIT license
# that can be found in the LICENSE file.

ARG GO_IMAGE=golang:1.15
ARG RUNTIME_IMAGE=debian:stretch-slim

# Build the manager binary
FROM ${GO_IMAGE} as builder

# Copy in the go src
WORKDIR /go/src/kubecube-webconsole
COPY . .

# Build
# TARGETARCH is set automatically by buildx; a plain native build leaves it
# empty, which makes GOARCH fall back to the build host's architecture.
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH GO111MODULE=on go build -mod=vendor -a -o webconsole main.go

# Copy the ripple into a thin image
FROM ${RUNTIME_IMAGE}
WORKDIR /
COPY --from=builder /go/src/kubecube-webconsole/webconsole .
ENTRYPOINT ["/webconsole"]