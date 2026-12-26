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
	"encoding/json"
	"errors"
	"fmt"
	"github.com/emicklei/go-restful"
	"github.com/kubecube-io/kubecube/pkg/clog"
	"github.com/kubecube-io/kubecube/pkg/utils/constants"
	"github.com/patrickmn/go-cache"
	"gopkg.in/igm/sockjs-go.v2/sockjs"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"kubecube-webconsole/errdef"
	"kubecube-webconsole/utils"
	"net/http"
)

const PlatformKubeCube = "kubecube"

// Initialize copies the parsed command-line options into the runtime clients.
func Initialize() {
	clog.Info("webconsole initializing")

	initConfig()
	initAudit()

	clog.Info("webconsole initialized")
}

func CreateHTTPAPIHandler() http.Handler {
	wsContainer := restful.NewContainer()
	wsContainer.EnableContentEncoding(true)

	apiV1Ws := new(restful.WebService)
	apiV1Ws.Filter(PodAuthorityVerify)

	apiV1Ws.Path("/api/v1").
		Consumes(restful.MIME_JSON).
		Produces(restful.MIME_JSON)

	apiV2Ws := new(restful.WebService)

	apiV2Ws.Path("/api/v1/extends").
		Consumes(restful.MIME_JSON).
		Produces(restful.MIME_JSON)

	wsContainer.Add(apiV1Ws)
	wsContainer.Add(apiV2Ws)

	apiV1Ws.Route(
		apiV1Ws.GET("{cluster}/namespace/{namespace}/pod/{pod}/shell/{container}").
			To(handleExecShell).
			Writes(TerminalResponse{}))
	//apiV1Ws.Route(
	//	apiV1Ws.GET("{cluster}/pod/{namespace}/{pod}/shell/{container}").
	//		To(handleExecShell).
	//		Writes(TerminalResponse{}))
	apiV2Ws.Route(
		apiV2Ws.GET("cloudShell/clusters/{cluster}").
			To(handleCloudShellExec).
			Writes(TerminalResponse{}))

	return wsContainer

}

// CreateAttachHandler is called from main for /api/sockjs
func CreateAttachHandler(path string) http.Handler {
	return sockjs.NewHandler(path, sockjs.DefaultOptions, handleTerminalSession)
}

// Handles execute shell API call
func handleExecShell(request *restful.Request, response *restful.Response) {

	sessionId, err := utils.GenTerminalSessionId()
	if err != nil {
		clog.Error("generate session id failed. Error msg: " + err.Error())
		errdef.HandleInternalError(response, err)
		return
	}
	clog.Info("sessionId: %s", sessionId)

	clusterName := request.PathParameter("cluster")

	// get restClient from map base on clusterName
	_, err = getNonControlCfg(clusterName)
	if err != nil {
		clog.Error("fail to fetch rest.config for cluster [%s], msg: %v", clusterName, err)
		errdef.HandleInternalErrorByCode(response, errdef.ClusterInfoNotFound)
		return
	}

	cInfo, errInfo := getConnInfo(request)
	if errInfo != nil {
		errdef.HandleInternalErrorByCode(response, *errInfo)
		return
	}
	cacheConnInfo(sessionId, cInfo)

	_ = response.WriteHeaderAndEntity(http.StatusOK, terminalResponse(sessionId, cInfo))
}

func cacheConnInfo(sessionId string, info *ConnInfo) {
	v, _ := json.Marshal(info)
	// save container-connect info to sync.Map
	connMap.Store(sessionId, string(v))
}

func getConnInfo(request *restful.Request) (*ConnInfo, *errdef.ErrorInfo) {
	clusterName := request.PathParameter("cluster")
	namespace := request.PathParameter("namespace")
	podName := request.PathParameter("pod")
	containerName := request.PathParameter("container")

	scriptUser := request.QueryParameter("user")
	scriptUID := request.QueryParameter("uid")
	scriptUserAuth := request.QueryParameter("auth")

	// Audit related info
	webUser := request.QueryParameter("webuser")
	platform := request.QueryParameter("platform")
	// 未传入platform信息时，认为是KubeCube页面传入的
	if platform == "" {
		platform = PlatformKubeCube
	}

	remoteIP := request.QueryParameter("remote_ip")
	if remoteIP == "" {
		remoteIP = request.HeaderParameter("X-Forwarded-For")
	}

	ua := request.QueryParameter("user_agent")
	if ua == "" {
		ua = request.HeaderParameter("User-Agent")
	}

	return &ConnInfo{
		Namespace:      namespace,
		PodName:        podName,
		ContainerName:  containerName,
		ClusterName:    clusterName,
		ScriptUID:      scriptUID,
		ScriptUser:     scriptUser,
		ScriptUserAuth: scriptUserAuth,
		AuditRawInfo: &AuditRawInfo{
			RemoteIP:  remoteIP,
			UserAgent: ua,
			WebUser:   webUser,
			Platform:  platform,
		},
	}, nil
}

// init rest.Config base on kubeconfig
func initKubeConf(kubeConfData string) *rest.Config {
	var err error
	cfg, err := clientcmd.RESTConfigFromKubeConfig([]byte(kubeConfData))
	if err != nil {
		clog.Error("init kubeconfig failed, error msg: %s", err.Error())
		return nil
	}
	return normalizeRESTConfig(cfg)
}

// RESTClientFor needs an API path, group version and serializer; a raw
// kubeconfig (or rest.InClusterConfig) has none of them.
func normalizeRESTConfig(cfg *rest.Config) *rest.Config {
	groupVersion := schema.GroupVersion{
		Group:   "",
		Version: "v1",
	}
	cfg.GroupVersion = &groupVersion
	cfg.APIPath = "/api"
	cfg.ContentType = runtime.ContentTypeJSON
	cfg.NegotiatedSerializer = scheme.Codecs
	return cfg
}

// get cfg from cache, if it is not in the cache, get it from K8s and update cache
func getNonControlCfg(clusterName string) (cfg *rest.Config, err error) {
	// _local_cluster is the pivot itself; it has no Cluster CR to look up.
	if clusterName == constants.LocalCluster {
		cfg, err := rest.InClusterConfig()
		if err != nil {
			return nil, err
		}
		return normalizeRESTConfig(cfg), nil
	}
	v, ok := configMap.Get(clusterName)
	if ok {
		return v.(*rest.Config), nil
	}
	// get cfg from k8s
	clog.Info("cluster [%s] config expire ot not exist in cache, try to fetch from K8s", clusterName)
	ci, err := GetClusterInfoByName(clusterName)
	if err != nil {
		return nil, err
	}
	data := string(ci.Spec.KubeConfig)
	// init rest client config, put it to cache
	NCfg := initKubeConf(data)
	if NCfg != nil {
		clog.Info("init rest client for cluster [%s] from config from K8s success", clusterName)
		configMap.Set(clusterName, NCfg, cache.DefaultExpiration)
	} else {
		msg := fmt.Sprintf("init rest client for cluster [%s] from config from db Fail, config data: %v", clusterName, data)
		clog.Error(msg)
		return nil, errors.New(msg)
	}
	return NCfg, nil
}
