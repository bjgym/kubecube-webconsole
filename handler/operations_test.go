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
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type testSocket struct {
	data   string
	code   uint32
	reason string
}

func (s *testSocket) ID() string            { return "s1" }
func (s *testSocket) Recv() (string, error) { return s.data, nil }
func (s *testSocket) Send(string) error     { return nil }
func (s *testSocket) Close(code uint32, reason string) error {
	s.code = code
	s.reason = reason
	return nil
}

func TestBindErrors(t *testing.T) {
	for data, want := range map[string]uint32{"{": 4001, `{"Op":"stdin"}`: 4001, `{"Op":"bind","SessionID":"missing"}`: 4002} {
		s := &testSocket{data: data}
		handleTerminalSession(s)
		if s.code != want || s.reason == "" {
			t.Fatalf("%s: %+v", data, s)
		}
	}
}
func TestHostAndFallback(t *testing.T) {
	same := terminalResponse("s", &ConnInfo{ClusterName: "member"})
	moved := terminalResponse("s", &ConnInfo{ClusterName: "member", PodClusterName: "pivot"})
	if same.PodClusterName != "member" || moved.ClusterName != "member" || moved.PodClusterName != "pivot" {
		t.Fatal(same, moved)
	}
	err := errors.New("stat /bin/bash: no such file or directory")
	if !shouldFallback([]string{"/bin/bash"}, err) || shouldFallback([]string{"/bin/bash"}, errors.New("network lost")) || shouldFallback([]string{"/bin/sh"}, err) || shouldFallback([]string{"/init.sh", "-u", "user"}, err) {
		t.Fatal("unsafe shell fallback")
	}
}
func TestParsedOptionsAndTerminalAudit(t *testing.T) {
	oldNS, oldDP, oldURL, oldAudit, oldOut := *appNamespace, *cloudShellDpName, *auditURL, *enableAudit, *enableStdoutAudit
	defer func() {
		*appNamespace, *cloudShellDpName, *auditURL, *enableAudit, *enableStdoutAudit = oldNS, oldDP, oldURL, oldAudit, oldOut
		Initialize()
	}()
	*enableAudit, *appNamespace, *auditURL = true, "custom-system", ""
	Initialize()
	if AuditAdapter.URL != "http://audit.custom-system:8888/api/v1/cube/audit/webconsole" {
		t.Fatal("wrong audit endpoint for a custom namespace")
	}
	*enableAudit = false
	Initialize()
	if AuditAdapter != nil {
		t.Fatal("disabled client kept an audit destination")
	}
	received := make(chan AuditMsg, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg AuditMsg
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
		}
		received <- msg
	}))
	defer srv.Close()
	*appNamespace, *cloudShellDpName, *auditURL, *enableAudit, *enableStdoutAudit = "dev", "custom", srv.URL, true, false
	Initialize()
	if CloudShellNs != "dev" || CloudShellDpName != "custom" || AuditAdapter.URL != srv.URL {
		t.Fatal("gateway ignored parsed settings")
	}
	s := &testSocket{data: `{"Op":"stdin","Data":"echo audit-112\r"}`}
	term := TerminalSession{id: "s1", sockJSSession: s, stdinBuffer: &bytes.Buffer{}, cInfo: &ConnInfo{PodName: "pod1", AuditRawInfo: &AuditRawInfo{WebUser: "user1"}}}
	if _, err := term.Read(make([]byte, 128)); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-received:
		if msg.SessionID != "s1" || msg.Data != "echo audit-112" || msg.DataType != "stdin" || msg.WebUser != "user1" || msg.PodName != "pod1" || msg.CreateTime.IsZero() {
			t.Fatalf("%+v", msg)
		}
	case <-time.After(time.Second * 2):
		t.Fatal("missing audit event")
	}
	if _, err := term.Write([]byte("private output")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-received:
		t.Fatal("stdout recorded while disabled")
	case <-time.After(50 * time.Millisecond):
	}
}
