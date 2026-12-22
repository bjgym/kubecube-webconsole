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

package errdef

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/kubecube-io/kubecube/pkg/clog"
)

type ErrorInfo struct {
	Code      int    `json:"Code"`
	ErrorCode string `json:"ErrorCode"`
	Msg       string `json:"Message"`
}

var (
	ClusterInfoNotFound    = ErrorInfo{http.StatusInternalServerError, "ClusterInfoNotFound", "Cluster not found."}
	InternalServerError    = ErrorInfo{http.StatusInternalServerError, "InternalServerError", "Internal server error."}
	NoRunningPod           = ErrorInfo{http.StatusInternalServerError, "NoRunningPod", "No running pod available."}
	ControlClusterNotFound = ErrorInfo{http.StatusInternalServerError, "ControlClusterNotFound", "Control cluster not found."}
	InvalidToken           = &ErrorInfo{http.StatusUnauthorized, "InvalidToken", "Token invalid."}
)

func (ei ErrorInfo) WithMarshal() []byte {
	res, err := json.Marshal(ei)
	if err != nil {
		clog.Error("Json marshal failed, %s", err.Error())
	}
	return res
}

func (ei ErrorInfo) Error() string {
	return fmt.Sprintf("errorCode: %d, errorMsg %s", ei.Code, ei.Msg)
}
