# Copyright 2021 The KubeCube Authors. All rights reserved.
# Use of this source code is governed by the MIT license
# that can be found in the LICENSE file.

IMG ?= docker-hub.gitee.work/gitee-test/webconsole:v1.3.1
MULTI_ARCH ?= false

# Get the currently used golang install path (in GOPATH/bin, unless GOBIN is set)
ifeq (,$(shell go env GOBIN))
GOBIN=$(shell go env GOPATH)/bin
else
GOBIN=$(shell go env GOBIN)
endif

GOFILES=$(shell find . -name "*.go" -type f -not -path "./vendor/*")

all: build

.PHONY: all build
build:
	go build -mod=vendor -o bin/webconsole .

##@ General

# The help target prints out all targets with their descriptions organized
# beneath their categories. The categories are represented by '##@' and the
# target descriptions by '##'. The awk commands is responsible for reading the
# entire set of makefiles included in this invocation, looking for lines of the
# file as xyz: ## something, and then pretty-format the target and help. Then,
# if there's a line with ##@ something, that gets pretty-printed as a category.
# More info on the usage of ANSI control characters for terminal formatting:
# https://en.wikipedia.org/wiki/ANSI_escape_code#SGR_parameters
# More info on the awk command:
# http://linuxcommand.org/lc3_adv_awk.php


# The CloudShell base image. cloudshell/{amd64,arm64}/Dockerfile take it as
# BASE_IMG and copy kubectl into it. Nothing else builds it, and the tag is a
# local one on purpose: the base is consumed either by an image built on the same
# machine or by the offline bundle, never pulled from a registry. The comments in
# those two Dockerfiles have pointed at `make base-image` since they were written;
# this is that target.
CLOUDSHELL_BASE_IMG ?= kubecube/cloudshell-base:24.04

base-image: ## Build the CloudShell base image for this host's architecture.
	docker build -f ./cloudshell/base/Dockerfile -t ${CLOUDSHELL_BASE_IMG} ./cloudshell

docker-build-webconsole:  #test ## Build docker image with the manager.
	docker build -f ./Dockerfile -t ${IMG} .

docker-build-webconsole-multi-arch:  #test
	MULTI_ARCH=true
	docker buildx build -f ./Dockerfile -t ${IMG} --platform=linux/arm,linux/arm64,linux/amd64 . --push

lint: golangci-lint ## Run golangci-lint
	$(GOLANGCI-LINT) run --timeout=10m

GOLANGCI-LINT = ./bin/golangci-lint
golangci-lint: ## Download golangci-lint locally if necessary.
	$(call get-golangci-lint,$(GOLANGCI-LINT))

define get-golangci-lint
@[ -f $(1) ] || { \
set -e ;\
curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/master/install.sh | sh -s v1.45.2 ;\
}
endef
