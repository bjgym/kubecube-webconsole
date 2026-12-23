#!/bin/sh
# Build and push the CloudShell image as docker-hub.gitee.work/gitee-test/<name>:<tag>.
# Usage: DRY_RUN=true sh kubecube-webconsole/cloudshell/build.sh

set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)

REGISTRY="${REGISTRY:-docker-hub.gitee.work}"
NAMESPACE="${NAMESPACE:-gitee-test}"
REGISTRY_USER="${REGISTRY_USER:-gitee}"
REGISTRY_PASSWORD="${REGISTRY_PASSWORD:-gitee}"
PLATFORMS="${PLATFORMS:-linux/amd64,linux/arm64}"
PUSH="${PUSH:-true}"
DRY_RUN="${DRY_RUN:-false}"
BUILDX_BUILDER="${BUILDX_BUILDER:-}"

IMAGE_NAME="${IMAGE_NAME:-cloudshell}"
TAG="${TAG:-v1.2.6}"
KUBECTL_VERSION="${KUBECTL_VERSION:-v1.28.15}"
BASE_IMAGE="${BASE_IMAGE:-docker-hub.gitee.work/gitee-test/ubuntu:24.04}"
APT_MIRROR="${APT_MIRROR:-${UBUNTU_APT_MIRROR:-}}"
KUBECTL_MIRROR="${KUBECTL_MIRROR:-}"
KUBECTL_MIRROR="${KUBECTL_MIRROR%/}"

TARGET_IMAGE="${REGISTRY}/${NAMESPACE}/${IMAGE_NAME}:${TAG}"
DOCKERFILE="${SCRIPT_DIR}/Dockerfile.multiarch"
CONTEXT="${SCRIPT_DIR}"

ensure_buildx_builder() {
  if docker buildx inspect 2>/dev/null | grep -q '^Driver:[[:space:]]*docker-container$'; then
    return 0
  fi
  if ! docker buildx inspect kubecube-multiarch >/dev/null 2>&1; then
    docker buildx create --name kubecube-multiarch --driver docker-container >/dev/null
  fi
  docker buildx use kubecube-multiarch
}

case "${PUSH}" in
  true)
    OUTPUT_FLAG=--push
    ;;
  false)
    case "${PLATFORMS}" in
      *,*)
        echo "error: multi-platform builds require PUSH=true (PLATFORMS=${PLATFORMS})" >&2
        exit 1
        ;;
    esac
    OUTPUT_FLAG=--load
    ;;
  *)
    echo "error: PUSH must be true or false (got '${PUSH}')" >&2
    exit 1
    ;;
esac

set -- buildx build --platform "${PLATFORMS}"
if [ -n "${BUILDX_BUILDER}" ]; then
  set -- "$@" --builder "${BUILDX_BUILDER}"
fi
set -- "$@" --build-arg "KUBECTL_VERSION=${KUBECTL_VERSION}"
set -- "$@" --build-arg "BASE_IMAGE=${BASE_IMAGE}"
if [ -n "${APT_MIRROR}" ]; then
  set -- "$@" --build-arg "APT_MIRROR=${APT_MIRROR}"
fi
if [ -n "${KUBECTL_MIRROR}" ]; then
  set -- "$@" --build-arg "KUBECTL_MIRROR=${KUBECTL_MIRROR}"
fi
set -- "$@" -f "${DOCKERFILE}" -t "${TARGET_IMAGE}" "${OUTPUT_FLAG}" "${CONTEXT}"

if [ "${DRY_RUN}" = "true" ]; then
  printf 'DRY_RUN: target image: %s\n' "${TARGET_IMAGE}"
  if [ "${PUSH}" = "true" ]; then
    printf 'DRY_RUN: printf '\''%%s\\n'\'' "$REGISTRY_PASSWORD" | docker login %s -u %s --password-stdin\n' "${REGISTRY}" "${REGISTRY_USER}"
  fi
  printf 'DRY_RUN: docker'
  for arg in "$@"; do
    printf ' %s' "${arg}"
  done
  printf '\n'
  exit 0
fi

[ -f "${DOCKERFILE}" ] || {
  echo "error: Dockerfile not found: ${DOCKERFILE}" >&2
  exit 1
}

if [ "${PUSH}" = "true" ]; then
  if [ -z "${BUILDX_BUILDER}" ]; then
    ensure_buildx_builder
  fi
  printf '%s\n' "${REGISTRY_PASSWORD}" | docker login "${REGISTRY}" -u "${REGISTRY_USER}" --password-stdin
fi

docker "$@"
