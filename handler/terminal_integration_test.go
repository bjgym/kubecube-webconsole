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
	"net/http"
	"net/url"
	"os"
	"regexp"
	"testing"
	"time"
)

type auditObserver struct {
	http.RoundTripper
	results chan bool
}

func (o auditObserver) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := o.RoundTripper.RoundTrip(r)
	o.results <- (err == nil && res.StatusCode == http.StatusOK)
	return res, err
}

// The sibling audit integration test supplies a loopback receiver and a
// synthetic session ID. Exercise normal line collection and the audit client.
func TestTerminalSendToAudit(t *testing.T) {
	receiver, id := os.Getenv("TERMINAL_TEST_AUDIT"), os.Getenv("TERMINAL_TEST_ID")
	if receiver == "" {
		t.Skip("started by the audit terminal round trip")
	}
	if !regexp.MustCompile(`^http://127\.0\.0\.1:[0-9]{1,5}$`).MatchString(receiver) || !regexp.MustCompile(`^term[0-9]+$`).MatchString(id) {
		t.Fatal("invalid test receiver or ID")
	}
	oldURL, oldAudit, oldOut := *auditURL, *enableAudit, *enableStdoutAudit
	defer func() { *auditURL, *enableAudit, *enableStdoutAudit = oldURL, oldAudit, oldOut; Initialize() }()
	*auditURL, *enableAudit, *enableStdoutAudit = "", true, false
	Initialize()
	// Preserve the production route. Only replace the service origin with
	// the integration test's loopback listener.
	endpoint, err := url.Parse(AuditAdapter.URL)
	if err != nil {
		t.Fatal(err)
	}
	AuditAdapter.URL = receiver + endpoint.RequestURI()
	observed := make(chan bool, 5)
	AuditAdapter.HttpClient.Transport = auditObserver{AuditAdapter.HttpClient.Transport, observed}
	line, _ := json.Marshal(map[string]string{"Op": "stdin", "Data": "echo " + id + "\r"})
	term := TerminalSession{id: id, sockJSSession: &testSocket{data: string(line)}, stdinBuffer: &bytes.Buffer{}, cInfo: &ConnInfo{PodName: "terminal-pod", AuditRawInfo: &AuditRawInfo{WebUser: "terminal-user"}}}
	if _, err := term.Read(make([]byte, 256)); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-observed:
		if !ok {
			t.Fatal("command was refused")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("audit timeout")
	}
	if _, err := term.Write([]byte("unrecorded stdout")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-observed:
		t.Fatal("stdout recorded while disabled")
	case <-time.After(200 * time.Millisecond):
	}
}
