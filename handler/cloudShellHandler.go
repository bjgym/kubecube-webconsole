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
	"encoding/json"
	"errors"
	"fmt"
	"kubecube-webconsole/errdef"
	"kubecube-webconsole/utils"
	"math/rand"
	"net/http"

	clog "github.com/astaxie/beego/logs"
	"github.com/emicklei/go-restful"
	"github.com/kubecube-io/kubecube/pkg/utils/constants"
	v12 "k8s.io/api/core/v1"
	"k8s.io/client-go/rest"
)

func handleCloudShellExec(request *restful.Request, response *restful.Response) {
	// check cluster exists
	clusterName := request.PathParameter("cluster")
	clusterInfo, err := GetClusterInfoByName(clusterName)
	if err != nil {
		clog.Warn("get cluster failed. Error msg: " + err.Error())
		errdef.HandleInternalError(response, err)
		return
	}
	if clusterInfo == nil {
		errdef.HandleInternalErrorByCode(response, errdef.ClusterInfoNotFound)
		return
	}
	// The session belongs to the cluster the user asked for; the pod may run in
	// that cluster or, while a cluster may not run a shell yet, in the pivot.
	// podCluster tracks which of the two the chosen pod came from, because the
	// exec has to be addressed to that one.
	var pods v12.PodList
	podCluster := clusterName
	cfg, err := getNonControlCfg(clusterName)
	if err == nil {
		err = listCloudShellPods(cfg, &pods)
		if err == nil && fetchRandomRunningPod(pods.Items) == nil {
			err = fmt.Errorf("cluster %v has no running cloud shell pod", clusterName)
		}
	}
	if err != nil {
		clog.Warn("cloud shell is unavailable in cluster %v, using the pivot instead: %v", clusterName, err)
		cfg, err = getControlCluster()
		if err != nil {
			clog.Error("fail to fetch control cluster, msg: %v", err)
			errdef.HandleInternalErrorByCode(response, errdef.ControlClusterNotFound)
			return
		}
		if err = listCloudShellPods(cfg, &pods); err != nil {
			clog.Info("Fetch pods of cloud shell fail, err msg: %v", err)
			errdef.HandleInternalError(response, errdef.InternalServerError)
			return
		}
		podCluster = constants.LocalCluster
	}

	// choose one pod in running status randomly
	runningPod := fetchRandomRunningPod(pods.Items)
	if runningPod == nil {
		clog.Info("No running pod of cloud shell available!")
		errdef.HandleInternalError(response, errdef.NoRunningPod)
		return
	}

	containerName := runningPod.Spec.Containers[0].Name
	podName := runningPod.Name

	scriptUser := utils.GetUserFromReq(request)
	if scriptUser == "" {
		scriptUser = request.QueryParameter("user")
	}

	shellConnInfo := ConnInfo{
		Namespace:     CloudShellNs,
		PodName:       podName,
		ContainerName: containerName,
		// the cluster the session was opened for, which is also the cluster its
		// kubeconfig and its jail are keyed by
		ClusterName: clusterName,
		// where the pod actually is, which is the pivot when the requested
		// cluster runs no shell
		PodClusterName: podCluster,
		IsCloudShell:   true,
		// the script creates the jail and the in-container user from this name
		ScriptUser:   scriptUser,
		AuditRawInfo: &AuditRawInfo{WebUser: scriptUser, Platform: PlatformKubeCube, UserAgent: request.HeaderParameter("User-Agent"), RemoteIP: request.HeaderParameter("X-Forwarded-For")},
		Header:       request.Request.Header,
	}

	connInfoBytes, _ := json.Marshal(shellConnInfo)

	sessionId, err := utils.GenTerminalSessionId()
	if err != nil {
		clog.Error("Generate session id failed. Error msg: " + err.Error())
		errdef.HandleInternalError(response, err)
		return
	}
	clog.Info("SessionId: %s", sessionId)

	// save container-connect info to memory
	connMap.Store(sessionId, string(connInfoBytes))
	_ = response.WriteHeaderAndEntity(http.StatusOK, terminalResponse(sessionId, &shellConnInfo))
}

// listCloudShellPods fills pods with the cloud shell pods the given config can
// see in the cloud shell namespace.
func listCloudShellPods(cfg *rest.Config, pods *v12.PodList) error {
	restClient, err := rest.RESTClientFor(cfg)
	if err != nil {
		return err
	}

	return restClient.Get().Resource("pods").Namespace(CloudShellNs).
		Param("labelSelector", CloudShellLabelKey+"="+CloudShellDpName).
		Do(context.Background()).Into(pods)
}

func fetchRandomRunningPod(podArr []v12.Pod) *v12.Pod {
	var idxArr []int

	for idx, pod := range podArr {
		if isPodRunning(pod) {
			idxArr = append(idxArr, idx)
		}
	}
	if len(idxArr) == 0 {
		return nil
	}
	randomIdx := rand.Intn(len(idxArr))

	return &podArr[idxArr[randomIdx]]
}

// Returns true if given pod is in state ready or succeeded, false otherwise
func isPodRunning(pod v12.Pod) bool {
	if pod.Status.Phase == v12.PodRunning {
		for _, c := range pod.Status.Conditions {
			if c.Type == v12.PodReady {
				if c.Status == v12.ConditionFalse {
					return false
				}
			}
		}
		return true
	}
	return false
}

func getControlCluster() (cfg *rest.Config, err error) {
	controlCluster, err := GetPivotCluster()
	if err != nil {
		clog.Error("get control cluster err")
		return nil, errdef.ControlClusterNotFound
	}

	tmpCfg := initKubeConf(string(controlCluster.Spec.KubeConfig))
	if tmpCfg == nil {
		clog.Info("fail to init cfg for control cluster [%s], config: %v", controlCluster.GetName(), string(controlCluster.Spec.KubeConfig))
	}

	controlRestClient, err := rest.RESTClientFor(tmpCfg)
	if err != nil {
		msg := fmt.Sprintf("Fail to new rest client from control cluster [%s] with  kube config data, from cfg: %#v", controlCluster.GetName(), tmpCfg)
		clog.Info(msg)
		return nil, errors.New(msg)
	}

	pods := v12.PodList{}
	err = controlRestClient.Get().Resource("pods").Namespace(CloudShellNs).Param("labelSelector", CloudShellLabelKey+"="+CloudShellDpName).Do(context.Background()).Into(&pods)
	if err != nil {
		msg := fmt.Sprintf("Fetch pods of cloud shell fail in control cluster [%s] fail, err msg: %v", controlCluster.GetName(), err)
		clog.Info(msg)
		return nil, errors.New(msg)
	}

	if len(pods.Items) == 0 {
		msg := fmt.Sprintf("No pods of cloud shell in control cluster [%s]", controlCluster.GetName())
		clog.Info(msg)
		return nil, errors.New(msg)
	} else {
		cfg = tmpCfg
	}

	if cfg == nil {
		msg := fmt.Sprintf("Fail to get control cluster where pod of cloud-shell backend dp [%v] in namespace [%s] more than one!! please check if valid control cluster in Dd", CloudShellDpName, CloudShellNs)
		clog.Error(msg)
		return nil, errors.New(msg)
	}

	return cfg, nil

}
