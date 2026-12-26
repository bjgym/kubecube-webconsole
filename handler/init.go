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
	"github.com/patrickmn/go-cache"
	"k8s.io/klog/v2"
	"net/http"
	"time"
)

func initConfig() {
	CloudShellDpName = *cloudShellDpName
	CloudShellNs = *appNamespace
	configMap = cache.New(5*time.Minute, 5*time.Minute)
}

func initAudit() {
	if !*enableAudit {
		AuditAdapter = nil
		klog.Info("audit disabled")
		return
	}

	// 初始化http client
	httpClient := &http.Client{
		Transport: &http.Transport{
			MaxIdleConnsPerHost: MaxIdlePerHost,
		},
		Timeout: RequestTimeout * time.Second,
	}
	AuditAdapter = &auditAdapter{}
	AuditAdapter.HttpClient = httpClient
	AuditAdapter.URL = *auditURL
	if AuditAdapter.URL == "" {
		AuditAdapter.URL = "http://audit." + *appNamespace + ":8888/api/v1/cube/audit/webconsole"
	}
	AuditAdapter.Method = *auditMethod
	AuditAdapter.Header = *auditHeader
	klog.Info("terminal audit client initialized")
}
