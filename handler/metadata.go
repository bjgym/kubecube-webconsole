/*
Copyright 2021 KubeCube Authors
SPDX-License-Identifier: LicenseRef-MITC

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
*/

package handler

import (
	"bytes"
	"flag"
	"github.com/patrickmn/go-cache"
	"gopkg.in/igm/sockjs-go.v2/sockjs"
	"io"
	"k8s.io/client-go/tools/remotecommand"
	"net/http"
	"sync"
	"time"
)

const (
	LeaderElectionKey       = "kubecube-webconsole-leader-election-key"
	LeaderElectionNamespace = "kube-system"
	NamespaceKey            = "namespace"
	ClusterKey              = "cluster"
	KubeCubeChrootShPath    = "/kubecube-chroot.sh"
	CloudShellLabelKey      = "kubecube.io/app"
)

const (
	ResourceContainer = "container"
	IoStdin           = "stdin"
	IoStdout          = "stdout"
	IoStderr          = "stderr"
	TTY               = "tty"
)

// TerminalResponse is sent by handleExecShell. The Id is a random session id that binds the original REST request and the SockJS connection.
// Any clientapi in possession of this Id can hijack the terminal session.
type TerminalResponse struct {
	Id             string `json:"id,omitempty"`
	Message        string `json:"message,omitempty"`
	ClusterName    string `json:"clusterName"`
	PodClusterName string `json:"podClusterName"`
}

func terminalResponse(id string, info *ConnInfo) TerminalResponse {
	host := info.PodClusterName
	if host == "" {
		host = info.ClusterName
	}
	return TerminalResponse{Id: id, ClusterName: info.ClusterName, PodClusterName: host}
}

// ConnInfo stores container-connect related information
type ConnInfo struct {
	// ClusterName is the cluster the session was opened for. The jail's
	// kubeconfig and its directory are keyed by it, so it stays the cluster the
	// user asked for even when the pod runs somewhere else.
	ClusterName string `json:"clusterName"`
	// PodClusterName is the cluster the chosen pod actually runs in. A cluster
	// that runs no shell of its own is served by the pivot's pod, and the exec
	// has to be addressed to the cluster holding the pod — not to the one the
	// session is for. Empty means the two are the same.
	PodClusterName string `json:"podClusterName,omitempty"`
	PodName        string `json:"podName"`
	ContainerName  string `json:"containerName"`
	Namespace      string `json:"namespace"`
	ScriptUser     string `json:"scriptUser"` // the username used by the script in the container
	ScriptUID      string `json:"scriptUID"`  // the userid used by the script in the container
	// the user permission level used by the script in the container is customized by the user, such as dev, ops, admin
	ScriptUserAuth string        `json:"scriptUserAuth"`
	IsCloudShell   bool          `json:"isCloudShell"`
	AuditRawInfo   *AuditRawInfo `json:"audit_raw_info,omitempty"`
	Header         http.Header   `json:"header,omitempty"`
}

type AuditRawInfo struct {
	RemoteIP  string `json:"remote_ip,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	WebUser   string `json:"web_user,omitempty"`
	Platform  string `json:"platform,omitempty"`
}

var (
	configMap *cache.Cache // store kubeconfig information
	// store the information needed to connect to the container,
	// such as cluster name, namespace, pod name, container name, userinfo in the container, etc.
	connMap sync.Map

	CloudShellDpName string
	CloudShellNs     string
)

var (
	ServerPort        = flag.Int("serverPort", 9081, "set server port")
	scriptName        = flag.String("scriptName", "/init.sh", "script name with full path in container")
	cloudShellDpName  = flag.String("cloudShellDpName", "kubecube-cloud-shell", "deployment run on control cluster for cloud shell, for example,'kubecube-cloud-shell'")
	appNamespace      = flag.String("appNamespace", "kubecube-system", "namespace of cloud shell deployment, default same as kubecube-system")
	enableAudit       = flag.Bool("enableAudit", true, "enable audit function")
	enableStdoutAudit = flag.Bool("enableStdoutAudit", false, "enable stdout audit")
	auditURL          = flag.String("auditURL", "", "Terminal audit receiver. Defaults to http://audit.<appNamespace>:8888/api/v1/cube/audit/webconsole")
	auditMethod       = flag.String("auditMethod", "POST", "send audit message request method")
	auditHeader       = flag.String("auditHeader", "Content-Type=application/json;charset=UTF-8", "send audit message request header")
)

// TerminalSession implements PtyHandler (using a SockJS connection)
type TerminalSession struct {
	id            string
	sockJSSession sockjs.Session
	sizeChan      chan remotecommand.TerminalSize
	stdinBuffer   *bytes.Buffer
	cInfo         *ConnInfo
}

// TerminalMessage is the messaging protocol between ShellController and TerminalSession.
//
// OP      DIRECTION  FIELD(S) USED  DESCRIPTION
// ---------------------------------------------------------------------
// bind    fe->be     SessionID      Id sent back from TerminalResponse
// stdin   fe->be     Data           Keystrokes/paste buffer
// resize  fe->be     Rows, Cols     New terminal size
// stdout  be->fe     Data           Output from the process
// toast   be->fe     Data           OOB message to be shown to the user
type TerminalMessage struct {
	Op, Data, SessionID string
	Rows, Cols          uint16
}

// PtyHandler is what remotecommand expects from a pty
type PtyHandler interface {
	io.Reader
	io.Writer
	remotecommand.TerminalSizeQueue
}

// AuditMsg stores info sent to audit server
type AuditMsg struct {
	SessionID     string    `json:"session_id"`
	CreateTime    time.Time `json:"create_time"`
	PodName       string    `json:"pod_name,omitempty"`
	Namespace     string    `json:"namespace,omitempty"`
	ClusterName   string    `json:"cluster_name,omitempty"`
	Data          string    `json:"data"`
	DataType      string    `json:"data_type"` //stdin, stdout
	RemoteIP      string    `json:"remote_ip,omitempty"`
	UserAgent     string    `json:"user_agent,omitempty"`
	ContainerUser string    `json:"container_user,omitempty"`
	WebUser       string    `json:"web_user,omitempty"`
	Platform      string    `json:"platform,omitempty"` // 通过什么平台传入的，如严选SNest\严选Opera或者轻舟页面
}
