# kubecube-webconsole

> English | [中文文档](README-zh_CN.md)

### Architecture

kubecube-webconsole excludes two functions mainly:

-Real-time interaction between front-end and server
-Real-time interaction between the server and the computing cluster

The front end and the server use the websocket protocol to communicate, and the server and the container in the Kubernetes cluster use the SPDY protocol to communicate.

The overall architecture diagram is as follows:

![架构图](./images/webconsole架构图.png)

### Connection Process

1. The front end sends an http request to the server to obtain the sessionID for websocket connection verification
2. Create a websocket connection through the obtained sessionID (connection method: front-end through sockjs), then realize socket interaction, and obtain the data sent by the client (that is, the command entered at the client terminal)
3. Send the corresponding data to the specified container through client-go, get the returned data, and send it back to the client terminal
4. The client terminal uses xterm.js/hterm.js to do related display.

### Main Interface Definition

During the interaction between the front and webconsole, there is two API calls:

- Pass in the container load information to get the sessionId. The connection is a normal http connection:
  `/api/v1/{cluster}/namespace/{namespace}/pod/{pod}/shell/{container} ` return sample：
  `{  "id": "3a9ae585ceaa6e3b0c72c31b0c215187" }`
- Establish a websocket connection through sessionId. The webconsole service provides a sockjs interface. When the front end calls the sockjs interface, it is a normal http call. After the interface returns successfully, sockjs will automatically establish a websocket connection. Therefore, this API requires all nodes on the link to support websocket.
  API： `/api/sockjs/info?3a9ae585ceaa6e3b0c72c31b0c215187&t=1548837417633`
  The API has 2 URL parameters, the first is the sessionId (without key) obtained in the previous step, and the second is a timestamp (key is t).
  return sample：
  `{"websocket":true,"cookie_needed":false,"origins":["*:*"],"entropy":1983920037}`
  The value of websocket is `true`, indicates that the sockjs used in webconsole has the websocket function enabled, so the front-end sockJs will establish a websocket connection with webconsole.

## Building the cloudshell image

The root `make` target builds `bin/webconsole` locally. Set `-appNamespace`,
`-cloudShellDpName` and `-auditURL` at startup. If `-auditURL` is empty,
the gateway uses `http://audit.<appNamespace>:8888`. The terminal receiver is
`/api/v1/cube/audit/webconsole`. Input audit is on and output capture is off
by default. Use `/healthz` for process liveness and `/leader` for readiness.

A CloudShell response returns the target `clusterName` and actual host
`podClusterName` alongside `id`. When they differ, files live in the host
pod and kubectl addresses the target. After opening SockJS send
`{"Op":"bind","SessionID":"<id>"}` first, followed by
`{"Op":"resize","Rows":24,"Cols":80}` and `{"Op":"stdin","Data":"pwd\r"}`.
Display stdout separately from toast messages. For 4001 (bad first frame)
or 4002 (unknown session), request a new ID and repeat bind. For 4003 check
cluster connectivity. For 4004 check the Pod and available shell executables.

`make -C cloudshell local` builds locally. Use `make -C cloudshell preview IMG=...`
to inspect the registry, architectures and kubectl version. The release and
legacy architecture targets push images. After deployment compare the Pod's
`status.containerStatuses[].imageID` with the new registry digest.

The supported release path is the multi-arch image built from
`cloudshell/Dockerfile.multiarch`:

``` shell
make -C cloudshell release-image IMG=ghcr.io/<owner>/kubecube-cloudshell:<tag>
```

The `publish-cloudshell-image` GitHub Actions workflow does the same on every push
that touches `cloudshell/`, publishing:

``` text
ghcr.io/<owner>/kubecube-cloudshell:latest
ghcr.io/<owner>/kubecube-cloudshell:sha-<commit>
```

The image contains the supported Ubuntu base, sshd/supervisord session and a kubectl
selected by `KUBECTL_VERSION` (default `v1.28.15`). kubectl is downloaded per target
architecture and verified against the sha256 Kubernetes publishes next to the binary.
Set `cloudshell.image` to a full reference. An empty value selects the chart's
`global.images.cloudshell` under the configured global registry and project.

The legacy `base-image` / `multi-image` targets remain for environments that assemble
the base image and both architectures in separate steps; new releases should use
`release-image` and the GitHub Actions workflow.

## Local assembly for disconnected hosts

Prepare a local Ubuntu base with the packages and SSH configuration from
`Dockerfile.multiarch`, without SSH host keys. Use a distinct local tag per
architecture. Supply the corresponding Linux client and its published SHA256
from the same Kubernetes release. The build checks the base architecture,
client checksum and ELF architecture without executing target code or pushing.
Run the last command on a matching runner or an emulator.

```sh
make -C cloudshell local-prepared ARCH=arm64 ENGINE=podman \
  IMG=localhost/cloudshell:test-arm64 PREPARED_BASE=localhost/cloudshell-base:arm64 \
  KUBECTL_VERSION=v1.28.15 KUBECTL_FILE=/path/to/arm64/kubectl \
  KUBECTL_SHA256="$(awk 'NR==1{print $1}' /path/to/arm64/kubectl.sha256)"
make -C cloudshell smoke ENGINE=podman IMG=localhost/cloudshell:test-arm64 KUBECTL_VERSION=v1.28.15
```

Use `amd64` in place of `arm64` for x86 hosts. Normal startup generates SSH
host keys and creates runtime directories before starting supervisord. `smoke`
checks the default command, sshd readiness and client version in a disposable
container without networking. For a terminal audit round trip, see
the sibling audit repository's `TestTerminalRoundTrip` instructions.

## License

```
MITC License

Copyright (c) 2021 KubeCube Authors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

Claude Restriction: The Software, in whole or in part, may not be used,
directly or indirectly, by Claude or any Anthropic AI model, assistant, agent,
product, or service (including Claude, Claude Code, Claude.ai, and the
Anthropic API), including for training, fine-tuning, evaluation, inference,
code generation, or analysis. Any such use is expressly prohibited.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
