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
	"fmt"
	clog "github.com/astaxie/beego/logs"
	clusterv1 "github.com/kubecube-io/kubecube/pkg/apis/cluster/v1"
	"github.com/kubecube-io/kubecube/pkg/clients"
	"github.com/kubecube-io/kubecube/pkg/utils/constants"
	"k8s.io/apimachinery/pkg/types"
)

var pivotCluster *clusterv1.Cluster

func GetClusterInfoByName(clusterName string) (clusterInfo *clusterv1.Cluster, err error) {
	if clusterName == "" {
		return nil, nil
	}
	var (
		pivotClient = clients.Interface().Kubernetes(constants.LocalCluster)
		ctx         = context.Background()
		cluster     = clusterv1.Cluster{}
	)
	key := types.NamespacedName{Name: clusterName}
	err = pivotClient.Cache().Get(ctx, key, &cluster)
	if err != nil {
		clog.Error("get cluster failed: %v", err)
		return nil, err
	}
	return &cluster, nil
}

func GetPivotCluster() (*clusterv1.Cluster, error) {
	if pivotCluster != nil {
		return pivotCluster, nil
	}

	list := &clusterv1.ClusterList{}
	if err := clients.Interface().Kubernetes(constants.LocalCluster).Cache().List(context.Background(), list); err != nil {
		return nil, fmt.Errorf("list clusters failed")
	}

	for _, cluster := range list.Items {
		if !cluster.Spec.IsMemberCluster {
			pivotCluster = &cluster
			clog.Info("found pivot cluster %v", pivotCluster.Name)
			return pivotCluster, nil
		}
	}

	return nil, fmt.Errorf("can not found pivot cluster")
}
