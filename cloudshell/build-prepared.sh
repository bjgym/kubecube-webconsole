#!/bin/sh
set -eu
: "${ARCH:?Choose amd64 or arm64}"
: "${PREPARED_BASE:?Set PREPARED_BASE to a local Ubuntu image with the CloudShell dependencies installed}"
: "${KUBECTL_FILE:?Set KUBECTL_FILE to the downloaded Linux client}"
: "${KUBECTL_SHA256:?Supply its published SHA256}"
: "${IMG:?Set IMG to a new local tag}"
: "${KUBECTL_VERSION:?Set KUBECTL_VERSION to the selected release}"
case "$ARCH" in amd64) machine=62 ;; arm64) machine=183 ;; *) exit 2 ;; esac
engine=${ENGINE:-docker}
if [ "$("$engine" image inspect --format '{{.Architecture}}' "$PREPARED_BASE")" != "$ARCH" ]; then
  echo "PREPARED_BASE must already exist locally for linux/$ARCH" >&2
  exit 2
fi
work=$(mktemp -d)
[ -n "$work" ] && [ "$work" != / ] || exit 1
trap 'rm -rf "$work"' EXIT
cp "$KUBECTL_FILE" "$work/kubectl"
printf '%s  %s\n' "$KUBECTL_SHA256" "$work/kubectl" | sha256sum -c -
if [ "$(od -An -tx1 -N6 "$work/kubectl" | tr -d ' ')" != 7f454c460201 ] ||
   [ "$(od -An -tu2 -j18 -N2 "$work/kubectl" | tr -d ' ')" != "$machine" ]; then
  echo "Expected a Linux $ARCH kubectl binary" >&2
  exit 2
fi
cp "$ARCH/kubecube-chroot.sh" base/sshd.conf "$work/"
cp Dockerfile.prepared "$work/Dockerfile"
echo "Building local $IMG for linux/$ARCH using kubectl $KUBECTL_VERSION and $PREPARED_BASE"
"$engine" build --platform "linux/$ARCH" --network none --build-arg BASE_IMAGE="$PREPARED_BASE" \
  --build-arg KUBECTL_VERSION="$KUBECTL_VERSION" -t "$IMG" "$work"
