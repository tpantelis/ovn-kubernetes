// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package deployer

import (
	"slices"

	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/kind"
)

// ResourceOrder defines the deployment order for Kubernetes resources.
// Resources are deployed in this order to ensure dependencies are satisfied
var ResourceOrder = []string{
	kind.PriorityClass,
	kind.Namespace,
	kind.NetworkPolicy,
	kind.ResourceQuota,
	kind.LimitRange,
	kind.PodSecurityPolicy,
	kind.PodDisruptionBudget,
	kind.ServiceAccount,
	kind.Secret,
	"SecretList",
	kind.ConfigMap,
	kind.StorageClass,
	kind.PersistentVolume,
	kind.PersistentVolumeClaim,
	kind.CustomResourceDefinition,
	kind.ClusterRole,
	"ClusterRoleList",
	kind.ClusterRoleBinding,
	"ClusterRoleBindingList",
	kind.Role,
	"RoleList",
	kind.RoleBinding,
	"RoleBindingList",
	kind.Service,
	kind.NetworkAttachmentDefinition,
	kind.RouteAdvertisements,
	kind.DaemonSet,
	kind.Pod,
	kind.ReplicationController,
	kind.ReplicaSet,
	kind.Deployment,
	kind.HorizontalPodAutoscaler,
	kind.StatefulSet,
	kind.Job,
	kind.CronJob,
	kind.IngressClass,
	kind.Ingress,
	kind.APIService,
	kind.MutatingWebhookConfiguration,
	kind.ValidatingWebhookConfiguration,
	kind.ValidatingAdmissionPolicy,
	kind.ValidatingAdmissionPolicyBinding,
}

// IsKnownResourceType reports whether k appears in ResourceOrder. Kinds
// absent from ResourceOrder are never visited by the ordered deploy loop, so
// the deployer uses this to fail fast rather than silently drop a rendered
// manifest.
func IsKnownResourceType(k string) bool {
	return slices.Contains(ResourceOrder, k)
}
