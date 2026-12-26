#!/bin/sh
set -eu
: "${IMG:?Set IMG to a local CloudShell tag}"
: "${KUBECTL_VERSION:?Set the expected kubectl release}"
engine=${ENGINE:-docker}
container=$("$engine" run --pull never --network none -d "$IMG")
[ -n "$container" ] || exit 1
trap '"$engine" rm -f "$container" >/dev/null' EXIT
attempt=0
while [ "$attempt" -lt 30 ]; do
  if "$engine" exec "$container" supervisorctl status sshd 2>/dev/null | grep RUNNING; then
    "$engine" exec "$container" /usr/sbin/sshd -t
    version=$("$engine" exec "$container" kubectl version --client)
    printf '%s\n' "$version"
    printf '%s\n' "$version" | grep -Fx "Client Version: $KUBECTL_VERSION" >/dev/null
    exit 0
  fi
  [ "$("$engine" inspect --format '{{.State.Running}}' "$container")" = true ] || break
  attempt=$((attempt + 1))
  sleep 1
done
echo "CloudShell did not start sshd in $IMG" >&2
"$engine" logs "$container" >&2
exit 1
