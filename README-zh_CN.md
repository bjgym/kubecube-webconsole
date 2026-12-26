# kubecube-webconsole

### 总体架构

整个webconsole分为两个主要功能点:

- 前端与服务端的实时交互
- 服务端与计算集群的实时交互

其中前端与服务端采用websocket协议进行通信，服务端与Kubernetes集群中的容器使用SPDY协议进行通信。

整体的架构图如下：

![架构图](./images/webconsole架构图.png)

### webconsole连接流程

1. 前端发送一个http的请求至服务端获取websocket连接校验用的sessionID
2. 通过获取的sessionID创建一个websocket连接（连接的方式：前端通过sockjs）之后实现socket交互，获取客户端发送的数据（就是在恰客户端终端输入的命令）
3. 通过client-go发送对应的数据到指定容器，并获取返回数据，回传给客户端终端
4. 客户端终端通过xterm.js/hterm.js做相关的显示。

### 主要接口定义

页面跟webconsole交互过程中，会有两个API接口调用：

- 传入容器负载信息获取sessionId。该连接为普通http连接：
   `/api/v1/{cluster}/namespace/{namespace}/pod/{pod}/shell/{container} ` 返回样例：
   `{  "id": "3a9ae585ceaa6e3b0c72c31b0c215187" }`
- 通过sessionId建立websocket连接。 webconsole服务提供sockjs接口，前端调用sockjs接口时为普通http调用，该接口成功返回后会由sockjs自动建立websocket连接。因此该API需要链路上所有节点均支持websocket。
   后端支持的API： `/api/sockjs/info?3a9ae585ceaa6e3b0c72c31b0c215187&t=1548837417633`
   该API有2个URL参数，第1个是前一步骤获取到的sessionId（不带key），第二个是时间戳（key为t）。
   返回样例：
   `{"websocket":true,"cookie_needed":false,"origins":["*:*"],"entropy":1983920037}`
   其中websocket的值为`true`，表明webconsole中使用的sockjs使能了websocket功能，因此前端sockJs会建立起跟webconsole的websocket连接。

## 构建 cloudshell 镜像

根目录执行 `make` 在本地生成 `bin/webconsole`。启动时可设 `-appNamespace`、
`-cloudShellDpName`、`-auditURL`。`-auditURL` 为空时网关使用当前命名空间中的服务
`http://audit.<appNamespace>:8888`。终端专属接收路径为 `/api/v1/cube/audit/webconsole`，
默认采集输入，关闭输出采集。`/healthz` 检查进程存活，`/leader` 检查是否可接流量。

CloudShell 响应同时返回 `id`、目标 `clusterName` 和实际承载的 `podClusterName`。
二者不同时文件位于承载 Pod，kubectl 操作目标集群。SockJS 建连后首帧发送
`{"Op":"bind","SessionID":"<id>"}`，再发 `{"Op":"resize","Rows":24,"Cols":80}`
和 `{"Op":"stdin","Data":"pwd\r"}`。stdout 与 toast 分开展示。
4001 表示首帧错误，4002 表示会话未知，均需重新获取 ID 再绑定。
4003 应检查集群连通，4004 应确认 Pod 状态和可用的 shell。

`make -C cloudshell local` 只构建本地镜像。`make -C cloudshell preview IMG=...`
预览目标仓库、架构和 kubectl 版本。正式发布和旧分架构目标会推送镜像。
部署后将 Pod 的 `status.containerStatuses[].imageID` 与仓库中新标签的摘要比对。

正式发布路径是由 `cloudshell/Dockerfile.multiarch` 构建的多架构镜像：

``` shell
make -C cloudshell release-image IMG=ghcr.io/<owner>/kubecube-cloudshell:<tag>
```

`publish-cloudshell-image` GitHub Actions workflow 会在每次改动 `cloudshell/` 时执行同样的构建，并发布：

``` text
ghcr.io/<owner>/kubecube-cloudshell:latest
ghcr.io/<owner>/kubecube-cloudshell:sha-<commit>
```

镜像包含受支持的 Ubuntu base、sshd/supervisord 会话，以及由 `KUBECTL_VERSION`（默认 `v1.28.15`）选择的 kubectl。kubectl 按目标架构下载，并用 Kubernetes 与二进制一同发布的 sha256 校验。Chart 通过 `cloudshell.image` 覆盖使用该镜像；Chart 默认值仍保留上游 `docker.io/kubecube/cloudshell` 镜像。

旧的 `base-image` / `multi-image` 目标继续保留，供需要分步构建 base 和两个架构镜像的环境使用；新发布应使用 `release-image` 和 GitHub Actions workflow。

## 开源协议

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
