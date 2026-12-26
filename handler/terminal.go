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
	"encoding/json"
	"fmt"
	"k8s.io/klog/v2"
	"time"

	"github.com/kubecube-io/kubecube/pkg/clog"
	"gopkg.in/igm/sockjs-go.v2/sockjs"
	v1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	"strings"
)

// TerminalSize handles pty->process resize events
// Called in a loop from remotecommand as long as the process is running
func (t TerminalSession) Next() *remotecommand.TerminalSize {
	size := <-t.sizeChan
	return &size
}

// Read handles pty->process messages (stdin, resize)
// Called in a loop from remotecommand as long as the process is running
func (t TerminalSession) Read(p []byte) (int, error) {
	m, err := t.sockJSSession.Recv()
	if err != nil {
		return 0, err
	}

	if m == "ping" {
		_ = t.sockJSSession.Send("pong")
		return 0, nil
	}

	var msg TerminalMessage
	if err := json.Unmarshal([]byte(m), &msg); err != nil {
		return 0, err
	}

	switch msg.Op {
	case "stdin":
		clog.Debug("[%v] stdin msg.Data content bytes: %v", t.id, []byte(msg.Data))
		// The line is accumulated whether or not auditing is on: the hint below
		// needs the finished command, and the audit branch reads the same buffer,
		// so one accumulator serves both.
		// user enters the enter key
		if strings.HasSuffix(msg.Data, "\r") {
			// if no command in buffer, no need to send
			t.stdinBuffer.WriteString(strings.TrimSuffix(msg.Data, "\r"))
			if t.stdinBuffer.Len() != 0 {
				cmd := t.stdinBuffer.String()

				// Audit function
				if *enableAudit {
					go func(cmd string) {
						auditMsg := t.buildAuditMsg(cmd, "stdin")
						payload, err := json.Marshal(auditMsg)
						if err != nil {
							klog.Errorf("marshal stdin audit message failed, %v", err)
							return
						}
						AuditAdapter.Publish(string(payload), t.id)
					}(cmd)
				}

				go t.sendGetHint(cmd)
			}

			// clean buffer
			t.stdinBuffer.Reset()
		} else {
			t.stdinBuffer.WriteString(msg.Data)
		}
		return copy(p, msg.Data), nil
	case "resize":
		t.sizeChan <- remotecommand.TerminalSize{Width: msg.Cols, Height: msg.Rows}
		return 0, nil
	default:
		return 0, fmt.Errorf("unknown message type '%s'", msg.Op)
	}
}

// Write handles process->pty stdout
// Called from remotecommand whenever there is any output
func (t TerminalSession) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "OCI runtime exec failed") && missingShell(string(p), "/bin/bash") {
		return 0, fmt.Errorf("%s", p)
	}
	msg, err := json.Marshal(TerminalMessage{
		Op:   "stdout",
		Data: string(p),
	})
	if err != nil {
		return 0, err
	}

	if err = t.sockJSSession.Send(string(msg)); err != nil {
		return 0, err
	}

	// auditing is not enabled, or stdout auditing is not required, return directly
	if !*enableAudit || !*enableStdoutAudit {
		return len(p), nil
	}

	go func(data string) {
		auditMsg := t.buildAuditMsg(data, "stdout")
		payload, err := json.Marshal(auditMsg)
		if err != nil {
			klog.Errorf("marshal stdout audit message failed, %v", err)
			return
		}
		AuditAdapter.Publish(string(payload), t.id)
	}(string(p))

	return len(p), nil
}

// Close shuts down the SockJS connection and sends the status code and reason to the client
// Can happen if the process exits or if there is an error starting up the process
// For now the status code is unused and reason is shown to the user (unless "")
func (t TerminalSession) Close(status uint32, reason string) {
	t.sockJSSession.Close(status, reason)
}

// handleTerminalSession is Called by net/http for any new /api/sockjs connections
func handleTerminalSession(session sockjs.Session) {
	var (
		buf             string
		err             error
		msg             TerminalMessage
		terminalSession TerminalSession
	)

	if buf, err = session.Recv(); err != nil {
		clog.Error("handleTerminalSession: can't Recv: %v", err)
		return
	}

	if err = json.Unmarshal([]byte(buf), &msg); err != nil {
		_ = session.Close(4001, "Invalid JSON. Start a new session and send bind first.")
		return
	}

	if msg.Op != "bind" || msg.SessionID == "" {
		_ = session.Close(4001, "Expected bind with SessionID. Start a new session.")
		return
	}
	if _, ok := connMap.Load(msg.SessionID); !ok {
		_ = session.Close(4002, "Unknown session. Request a new session ID and reconnect.")
		return
	}

	restClient, cfg, info, err := getConfigs(msg.SessionID)
	if err != nil {
		_ = session.Close(4003, "Cannot open cluster connection. Check cluster status and reconnect.")
		return
	}

	terminalSession = TerminalSession{
		id:            msg.SessionID,
		sockJSSession: session,
		sizeChan:      make(chan remotecommand.TerminalSize),
		stdinBuffer:   bytes.NewBufferString(""),
		cInfo:         info,
	}

	clog.Info("connect to container with cluster: %s, namespace: %s, pod name: %s, container name: %s, session id: %s", info.ClusterName, info.Namespace, info.PodName, info.ContainerName, msg.SessionID)
	if err = connectToContainer(restClient, cfg, info, terminalSession); err != nil {
		clog.Error("connect to container failed, session id: %v , error message: %v", msg.SessionID, err.Error())
		terminalSession.Close(4004, err.Error())
		return
	}
	terminalSession.Close(1, "process exited")
}

func getConfigs(sessionID string) (*rest.RESTClient, *rest.Config, *ConnInfo, error) {
	var val string
	var err error
	var info *ConnInfo

	v, ok := connMap.Load(sessionID)
	if ok {
		val = v.(string)
	}

	err = json.Unmarshal([]byte(val), &info)
	if err != nil {
		clog.Error("Invalid terminal connection record: %v", err)
		return nil, nil, nil, err
	}

	// The exec is addressed to the cluster holding the pod. When a cluster runs
	// no shell of its own the session is served by the pivot's pod, so this
	// differs from info.ClusterName — using the latter addressed the pivot's pod
	// name to the member's apiserver, which answers 404 and closes the session
	// the moment it opens.
	podCluster := info.PodClusterName
	if podCluster == "" {
		podCluster = info.ClusterName
	}

	v, err = getNonControlCfg(podCluster)

	if err != nil {
		clog.Error("failed to fetch rest.config for cluster [%s], msg: %v", podCluster, err)
		return nil, nil, nil, err
	}

	cfg, _ := (v).(*rest.Config)

	restClient, err := rest.RESTClientFor(cfg)
	if err != nil {
		clog.Error("get rest client failed. Error msg: " + err.Error())
		return nil, nil, nil, err
	}
	return restClient, cfg, info, nil
}

func connectToContainer(k8sClient *rest.RESTClient, cfg *rest.Config, info *ConnInfo, ptyHandler PtyHandler) error {
	namespace := info.Namespace
	podName := info.PodName
	containerName := info.ContainerName

	// connect to control service
	var req *rest.Request
	if info.IsCloudShell {
		cmds := []string{KubeCubeChrootShPath, "-c", info.ClusterName}
		if info.ScriptUser != "" {
			cmds = append(cmds, "-u", info.ScriptUser)
		}
		for k, values := range info.Header {
			for _, value := range values {
				cmds = append(cmds, "-h")
				cmds = append(cmds, k+":"+value)
			}
		}
		req = k8sClient.Post().
			Resource("pods").
			Name(podName).
			Namespace(namespace).
			SubResource("exec").
			Param(ResourceContainer, containerName)

		req = req.VersionedParams(&v1.PodExecOptions{
			Command:   cmds,
			Container: containerName,
			Stdin:     true,
			Stdout:    true,
			Stderr:    true,
			TTY:       true,
		}, scheme.ParameterCodec)

		err := postReq(req, cfg, ptyHandler)
		if err != nil {
			clog.Error("run shell or connect to container error: %s", err)
			return err
		}
		return nil
	}

	cmds := buildCMD(info)
	req = k8sClient.Post().
		Resource("pods").
		Name(podName).
		Namespace(namespace).
		SubResource("exec").
		Param(ResourceContainer, containerName).
		Param(IoStdin, "true").
		Param(IoStdout, "true").
		Param(IoStderr, "true").
		Param(TTY, "true")
	req = req.VersionedParams(&v1.PodExecOptions{
		Command: cmds,
	}, scheme.ParameterCodec)

	// Retry only a missing default shell. Never bypass an explicit user launcher.
	err := postReq(req, cfg, ptyHandler)
	if shouldFallback(cmds, err) {
		cmds := []string{"/bin/sh"}
		req = k8sClient.Post().
			Resource("pods").
			Name(podName).
			Namespace(namespace).
			SubResource("exec").
			Param(ResourceContainer, containerName).
			Param(IoStdin, "true").
			Param(IoStdout, "true").
			Param(IoStderr, "true").
			Param(TTY, "true")
		req = req.VersionedParams(&v1.PodExecOptions{
			Command: cmds,
		}, scheme.ParameterCodec)
		clog.Info("try to connect to container with cmds: %v", cmds)
		shErr := postReq(req, cfg, ptyHandler)
		if shErr != nil {
			return fmt.Errorf("/bin/bash unavailable. /bin/sh fallback failed: %w", shErr)
		}
		return nil
	}
	return err
}

func shouldFallback(cmds []string, err error) bool {
	return err != nil && len(cmds) == 1 && cmds[0] == "/bin/bash" && missingShell(err.Error(), cmds[0])
}

func missingShell(msg, shell string) bool {
	return strings.Contains(msg, shell) && (strings.Contains(msg, "no such file or directory") ||
		strings.Contains(msg, "executable file not found") || strings.Contains(msg, "stat "+shell+": not found"))
}

func postReq(req *rest.Request, cfg *rest.Config, ptyHandler PtyHandler) error {
	exec, err := remotecommand.NewSPDYExecutor(cfg, "POST", req.URL())
	if err != nil {
		clog.Error("new SPDY executor failed, %v", err)
		return err
	}

	// Stream will block the current goroutine
	err = exec.Stream(remotecommand.StreamOptions{
		Stdin:             ptyHandler,
		Stdout:            ptyHandler,
		Stderr:            ptyHandler,
		TerminalSizeQueue: ptyHandler,
		Tty:               true,
	})
	return err
}

func buildCMD(info *ConnInfo) []string {
	userFlag := false
	cmds := []string{*scriptName}
	if info.ScriptUser != "" {
		userFlag = true
		cmds = append(cmds, "-u", info.ScriptUser)
	}
	if info.ScriptUID != "" {
		userFlag = true
		cmds = append(cmds, "-i", info.ScriptUID)
	}
	if info.ScriptUserAuth != "" {
		userFlag = true
		cmds = append(cmds, "-a", info.ScriptUserAuth)
	}

	// if front end does not specify the user in the container, run `/bin/bash` directly in the container
	if !userFlag {
		cmds = []string{"/bin/bash"}
	}

	return cmds
}

func (t TerminalSession) buildAuditMsg(cmd string, dataType string) *AuditMsg {
	msg := &AuditMsg{
		SessionID:     t.id,
		Data:          cmd,
		DataType:      dataType,
		CreateTime:    time.Now(),
		PodName:       t.cInfo.PodName,
		Namespace:     t.cInfo.Namespace,
		ClusterName:   t.cInfo.ClusterName,
		ContainerUser: t.cInfo.ScriptUser,
	}
	auditRawInfo := t.cInfo.AuditRawInfo
	if auditRawInfo != nil {
		msg.RemoteIP = auditRawInfo.RemoteIP
		msg.UserAgent = auditRawInfo.UserAgent
		msg.WebUser = auditRawInfo.WebUser
		msg.Platform = auditRawInfo.Platform
	}
	return msg
}
