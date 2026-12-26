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

package main

import (
	"context"
	"flag"
	"fmt"
	consolelog "kubecube-webconsole/clog"
	"net/http"
	"os"
	"time"

	"github.com/kubecube-io/kubecube/pkg/clients"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/leaderelection"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
	_ "net/http/pprof"
	ctrl "sigs.k8s.io/controller-runtime"

	"kubecube-webconsole/handler"
)

// leader flag
var leader = false

func main() {
	flag.Parse()
	clients.InitCubeClientSetWithOpts(nil)
	clog.InitCubeLoggerWithOpts(consolelog.NewLogConfig())
	handler.Initialize()
	// hostname is the key to select the master, so it must be terminated if it fails
	hostname, err := os.Hostname()
	if err != nil {
		clog.Fatal("failed to get hostname: %v", err)
	}

	client, err := kubernetes.NewForConfig(ctrl.GetConfigOrDie())
	if err != nil {
		clog.Error("problem new raw k8s clientSet: %v", err)
		return
	}

	runAPIServer()

	rl, err := resourcelock.New(resourcelock.ConfigMapsResourceLock,
		handler.LeaderElectionNamespace,
		handler.LeaderElectionKey,
		client.CoreV1(), nil,
		resourcelock.ResourceLockConfig{
			Identity: hostname,
		})
	if err != nil {
		clog.Error("error creating lock: %v", err)
	}

	le, err := leaderelection.NewLeaderElector(leaderelection.LeaderElectionConfig{
		Lock:          rl,
		LeaseDuration: 15 * time.Second,
		RenewDeadline: 10 * time.Second,
		RetryPeriod:   2 * time.Second,
		Callbacks: leaderelection.LeaderCallbacks{
			OnStartedLeading: func(ctx context.Context) {
				leader = true
			},
			OnStoppedLeading: func() {
				leader = false
				clog.Info("leader election lost")
			},
		},
	})
	if err != nil {
		clog.Error("leader election fail, be member")
	}
	le.Run(context.Background())
}

func runAPIServer() {
	// provide api for livenessProbe
	http.HandleFunc("/healthz", func(response http.ResponseWriter, request *http.Request) {
		clog.Debug("Health check")
		response.WriteHeader(http.StatusOK)
	})
	http.Handle("/api/", handler.CreateHTTPAPIHandler())
	http.Handle("/api/sockjs/", handler.CreateAttachHandler("/api/sockjs"))
	// provide api for readinessProbe，avoid service flow into in-leader pod
	http.HandleFunc("/leader", func(response http.ResponseWriter, request *http.Request) {
		statusCode := http.StatusOK
		if !leader {
			statusCode = http.StatusBadRequest
		}
		response.WriteHeader(statusCode)
	})

	go func() {
		err := http.ListenAndServe(fmt.Sprintf(":%d", *handler.ServerPort), nil)
		if err != nil {
			clog.Fatal("ListenAndServe failed，error msg: %s", err.Error())
		}
	}()
}
