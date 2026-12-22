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
	"context"
	"crypto/tls"
	"encoding/json"
	clog "github.com/astaxie/beego/logs"
	"github.com/emicklei/go-restful"
	v1 "github.com/kubecube-io/kubecube/pkg/apis/cluster/v1"
	"github.com/kubecube-io/kubecube/pkg/clients"
	"github.com/kubecube-io/kubecube/pkg/utils/constants"
	"github.com/kubecube-io/kubecube/pkg/utils/kubeconfig"
	"io/ioutil"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"kubecube-webconsole/utils"
	"net/http"
	"strings"
	"time"
)

type attributes struct {
	User            string `json:"user"`
	Verb            string `json:"verb"`
	Namespace       string `json:"namespace"`
	APIGroup        string `json:"apiGroup"`
	APIVersion      string `json:"apiVersion"`
	Resource        string `json:"resource"`
	Subresource     string `json:"subresource"`
	Name            string `json:"name"`
	ResourceRequest bool   `json:"resourceRequest"`
	Path            string `json:"path"`
	Cluster         string `json:"cluster"`
}

// podAuthorityVerify verify whether current user could access to pod
func PodAuthorityVerify(request *restful.Request, response *restful.Response, chain *restful.FilterChain) {
	clog.Info("request path parameters: %v", request.PathParameters())

	// two steps：
	// 1. determine whether the user has permission to operate the pod under the namespace
	// 2. determine whether the operated pod belongs to the namespace
	if !isAuthValid(request) {
		clog.Info("user has no permission to operate the pod or the pod does not belong to the namespace")
		_ = response.WriteHeaderAndEntity(http.StatusUnauthorized, TerminalResponse{Message: "permission denied"})
		return
	}
	if isNsOrPodBelongToNamespace(request) {
		chain.ProcessFilter(request, response)
	} else {
		_ = response.WriteHeaderAndEntity(http.StatusUnauthorized, TerminalResponse{Message: "the pod is not found"})
	}
}

// determine whether the user has permission to operate the pod under the namespace
func isAuthValid(request *restful.Request) bool {
	user := utils.GetUserFromReq(request)
	if user == "" {
		clog.Error("the user is not exists")
		return false
	}
	namespace := request.PathParameter(NamespaceKey)
	cluster := request.PathParameter(ClusterKey)
	attribute := &attributes{
		User:            user,
		Verb:            "get",
		Namespace:       namespace,
		Resource:        "pods",
		ResourceRequest: true,
		Cluster:         cluster,
	}
	bytesData, err := json.Marshal(attribute)
	if err != nil {
		clog.Error("marshal json error: %s", err)
		return false
	}
	// skip tsl verify
	c := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		Timeout:   5 * time.Second,
	}
	resp, err := c.Post(utils.GetKubeCubeSvc()+"/api/v1/cube/authorization/access",
		"application/json", strings.NewReader(string(bytesData)))
	if err != nil {
		clog.Error(err.Error())
		return false
	}
	if resp == nil {
		clog.Error("request to kubecube for auth failed, response is nil")
		return false
	}
	defer resp.Body.Close()
	body, _ := ioutil.ReadAll(resp.Body)
	if string(body) == "true" {
		return true
	}
	clog.Debug("kubecube auth response is false.")
	return false
}

// determine whether the operated pod belongs to the namespace
func isNsOrPodBelongToNamespace(request *restful.Request) bool {
	podName := request.PathParameter("pod")
	namespace := request.PathParameter("namespace")
	clusterName := request.PathParameter("cluster")
	pivotClient := clients.Interface().Kubernetes(constants.LocalCluster)
	memberCluster := v1.Cluster{}
	err := pivotClient.Cache().Get(request.Request.Context(), types.NamespacedName{Name: clusterName}, &memberCluster)
	if err != nil {
		clog.Error("get cluster list error: %s", err)
		return false
	}
	config := memberCluster.Spec.KubeConfig
	kubeConfig, err := kubeconfig.LoadKubeConfigFromBytes(config)
	if err != nil {
		clog.Error("convert kubeconfig error: %s", err)
		return false
	}
	clientSet, err := kubernetes.NewForConfig(kubeConfig)
	if err != nil {
		clog.Error("problem new raw k8s clientSet: %v", err)
		return false
	}

	pod, err := clientSet.CoreV1().Pods(namespace).Get(context.Background(), podName, metav1.GetOptions{})
	if err != nil {
		clog.Error("get pod error: %s", err)
	}
	if len(pod.Name) > 0 {
		return true
	}
	return false
}
