// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package deployer

import (
	"context"
	"fmt"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	k8sv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/kind"
)

// CleanupResources deletes all resources created by the OVNK8sOperator instance.
// This uses a simple label-based approach: iterate through resource types from ResourceOrder
// and delete any that match our labels.
func (d *resourceDeployer) CleanupResources(ctx context.Context, owner *k8sv1alpha1.OVNK8sOperator) error {
	logger := log.FromContext(ctx).WithValues("ovnk8sOperator", owner.Name)
	logger.Info("Starting resource cleanup")

	// Deletion only targets this instance's resources: the managed-by and
	// owner labels keep cleanup away from anything the operator did not deploy.
	labelSelector := client.MatchingLabels{
		ManagedByLabel: ManagedBy,
		OwnerLabel:     owner.GetName(),
	}

	deletedCount := 0
	errorCount := 0

	// Process each resource type from ResourceOrder in reverse order
	for _, resourceType := range slices.Backward(ResourceOrder) {
		// Skip list types as they're just for grouping
		if strings.HasSuffix(resourceType, "List") {
			continue
		}

		// Get minimal GVK info for this resource type
		gvk := getGVK(resourceType)
		if gvk == nil {
			// Skip unknown resource types
			logger.V(2).Info("Skipping unknown resource type", "type", resourceType)
			continue
		}

		list := &unstructured.UnstructuredList{}
		list.SetGroupVersionKind(schema.GroupVersionKind{
			Group:   gvk.Group,
			Version: gvk.Version,
			Kind:    gvk.Kind + "List",
		})

		listOptions := []client.ListOption{labelSelector}
		if isNamespacedResource(resourceType) {
			listOptions = append(listOptions, client.InNamespace(owner.Spec.Namespace))
		}

		err := d.List(ctx, list, listOptions...)
		if err != nil {
			// A kind whose API is not served on this cluster — an uninstalled
			// CRD, a removed built-in like PodSecurityPolicy — means the
			// operator never deployed it here, so there is nothing to clean
			// up. Any other failure — transient error, missing permission —
			// must count toward the error total: returning success would
			// remove the CR finalizer while owned resources of this kind
			// remain.
			if apierrors.IsNotFound(err) || apierrors.IsMethodNotSupported(err) || meta.IsNoMatchError(err) {
				logger.V(2).Info("Skipping resource type", "type", resourceType, "reason", err)
				continue
			}
			logger.Error(err, "Failed to list resources", "type", resourceType)
			errorCount++
			continue
		}

		for _, item := range list.Items {
			// Every operator instance names its CR the same, so the owner
			// label alone is ambiguous in a multi-instance deployment (one
			// operator per namespace): leave objects carrying another
			// instance's namespace label to that instance. Objects without
			// the label predate it and are assumed ours.
			if ownerNamespace := item.GetLabels()[OwnerNamespaceLabel]; ownerNamespace != "" && ownerNamespace != owner.GetNamespace() {
				continue
			}

			logger.V(2).Info("Deleting resource",
				"type", resourceType,
				"name", item.GetName(),
				"namespace", item.GetNamespace())

			if err := d.Delete(ctx, &item, client.PropagationPolicy(metav1.DeletePropagationBackground)); err != nil {
				if !apierrors.IsNotFound(err) {
					logger.Error(err, "Failed to delete resource",
						"type", resourceType,
						"name", item.GetName(),
						"namespace", item.GetNamespace())
					errorCount++
					continue
				}
			}
			deletedCount++
		}
	}

	logger.Info("Resource cleanup completed",
		"deletedCount", deletedCount,
		"errorCount", errorCount)

	if errorCount > 0 {
		return fmt.Errorf("cleanup completed with %d errors (deleted %d resources)", errorCount, deletedCount)
	}

	return nil
}

func isNamespacedResource(k string) bool {
	switch k {
	case kind.PriorityClass, kind.Namespace, kind.PodSecurityPolicy, kind.StorageClass,
		kind.PersistentVolume, kind.CustomResourceDefinition, kind.ClusterRole,
		kind.ClusterRoleBinding, kind.IngressClass, kind.APIService,
		kind.MutatingWebhookConfiguration, kind.ValidatingWebhookConfiguration,
		kind.ValidatingAdmissionPolicy, kind.ValidatingAdmissionPolicyBinding,
		kind.RouteAdvertisements:
		return false
	default:
		return true
	}
}

// getGVK returns GVK (Group, Version, Kind) info for common Kubernetes resources
func getGVK(k string) *schema.GroupVersionKind {
	switch k {
	// Core API (v1) - empty group
	case kind.Namespace, kind.ServiceAccount, kind.Secret, kind.ConfigMap, kind.Service,
		kind.PersistentVolume, kind.PersistentVolumeClaim, kind.Pod, kind.ReplicationController,
		kind.LimitRange, kind.ResourceQuota:
		return &schema.GroupVersionKind{Group: "", Version: "v1", Kind: k}

	// Apps API (apps/v1)
	case kind.Deployment, kind.DaemonSet, kind.StatefulSet, kind.ReplicaSet:
		return &schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: k}

	// Batch API (batch/v1)
	case kind.Job, kind.CronJob:
		return &schema.GroupVersionKind{Group: "batch", Version: "v1", Kind: k}

	// RBAC API (rbac.authorization.k8s.io/v1)
	case kind.ClusterRole, kind.ClusterRoleBinding, kind.Role, kind.RoleBinding:
		return &schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: k}

	// Networking API (networking.k8s.io/v1)
	case kind.NetworkPolicy, kind.Ingress, kind.IngressClass:
		return &schema.GroupVersionKind{Group: "networking.k8s.io", Version: "v1", Kind: k}

	// Policy API (policy/v1)
	case kind.PodDisruptionBudget:
		return &schema.GroupVersionKind{Group: "policy", Version: "v1", Kind: k}

	// Storage API (storage.k8s.io/v1)
	case kind.StorageClass:
		return &schema.GroupVersionKind{Group: "storage.k8s.io", Version: "v1", Kind: k}

	// Scheduling API (scheduling.k8s.io/v1)
	case kind.PriorityClass:
		return &schema.GroupVersionKind{Group: "scheduling.k8s.io", Version: "v1", Kind: k}

	// Extensions (apiextensions.k8s.io/v1)
	case kind.CustomResourceDefinition:
		return &schema.GroupVersionKind{Group: "apiextensions.k8s.io", Version: "v1", Kind: k}

	// Admission (admissionregistration.k8s.io/v1)
	case kind.MutatingWebhookConfiguration, kind.ValidatingWebhookConfiguration,
		kind.ValidatingAdmissionPolicy, kind.ValidatingAdmissionPolicyBinding:
		return &schema.GroupVersionKind{Group: "admissionregistration.k8s.io", Version: "v1", Kind: k}

	// Autoscaling (autoscaling/v2)
	case kind.HorizontalPodAutoscaler:
		return &schema.GroupVersionKind{Group: "autoscaling", Version: "v2", Kind: k}

	// API registration (apiregistration.k8s.io/v1)
	case kind.APIService:
		return &schema.GroupVersionKind{Group: "apiregistration.k8s.io", Version: "v1", Kind: k}

	// Multus (k8s.cni.cncf.io/v1)
	case kind.NetworkAttachmentDefinition:
		return &schema.GroupVersionKind{Group: "k8s.cni.cncf.io", Version: "v1", Kind: k}

	// OVN-Kubernetes (k8s.ovn.org/v1)
	case kind.RouteAdvertisements:
		return &schema.GroupVersionKind{Group: "k8s.ovn.org", Version: "v1", Kind: k}

	default:
		return nil
	}
}
