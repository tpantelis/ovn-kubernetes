// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package deployer

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	operatoralpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/kind"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/render"
)

// Interface deploys and cleans up the Kubernetes resources rendered for an
// OVNK8sOperator instance.
type Interface interface {
	// DeployComponentManifests deploys all manifests for a component in the
	// correct order and returns the workload resources that need validation.
	DeployComponentManifests(ctx context.Context, componentName string, manifests []*render.RenderedManifest,
		owner *operatoralpha1.OVNK8sOperator) ([]WorkloadResource, error)
	// CleanupResources deletes all resources created by the OVNK8sOperator instance.
	CleanupResources(ctx context.Context, owner *operatoralpha1.OVNK8sOperator) error
}

// resourceDeployer is the concrete Interface implementation.
type resourceDeployer struct {
	client.Client
	Scheme *runtime.Scheme
}

// Labels that identify the resources an OVNK8sOperator instance manages.
const (
	ComponentLabel = "ovnk8s-operator.ovn.org/component"
	ManagedByLabel = "app.kubernetes.io/managed-by"
	OwnerLabel     = "ovnk8s-operator.ovn.org/ovnk8soperator"

	// OwnerNamespaceLabel identifies the namespace of the OVNK8sOperator
	// instance that owns a resource. Every instance names its CR the same,
	// so in a multi-instance deployment (one operator per namespace) the
	// owner name alone cannot tell the instances apart.
	OwnerNamespaceLabel = "ovnk8s-operator.ovn.org/ovnk8soperator-namespace"

	// ManagedBy is the ManagedByLabel value on operator-managed resources.
	ManagedBy = "ovnk8s-operator"

	// FieldManager is the server-side apply field manager for the fields the
	// operator sets.
	FieldManager = ManagedBy
)

// WorkloadResource represents a main workload resource that needs validation
type WorkloadResource struct {
	Object client.Object
	Type   string
	Name   string
}

// New creates a new Interface implementation.
func New(k8sClient client.Client, scheme *runtime.Scheme) Interface {
	return &resourceDeployer{
		Client: k8sClient,
		Scheme: scheme,
	}
}

// DeployComponentManifests deploys all manifests for a component in the correct order
// Returns workload resources that need validation
func (d *resourceDeployer) DeployComponentManifests(ctx context.Context, componentName string, manifests []*render.RenderedManifest,
	owner *operatoralpha1.OVNK8sOperator) ([]WorkloadResource, error) {
	logger := log.FromContext(ctx).WithValues("component", componentName)

	logger.Info("Starting component deployment", "manifestCount", len(manifests))

	classified, err := d.classifyManifests(ctx, manifests)
	if err != nil {
		return nil, fmt.Errorf("failed to classify manifests: %w", err)
	}

	var workloadResources []WorkloadResource
	totalDeployed := 0

	// Deploy resources in predefined order
	for _, resourceType := range ResourceOrder {
		if resources, exists := classified[resourceType]; exists {
			logger.V(1).Info("Deploying resource type", "resourceType", resourceType, "resourceCount", len(resources))

			for _, manifest := range resources {
				obj, err := d.deployManifest(ctx, manifest, owner, componentName)
				if err != nil {
					return nil, fmt.Errorf("failed to deploy %s: %w", resourceType, err)
				}
				totalDeployed++

				// Track workload resources for validation
				if isWorkloadResource(resourceType) {
					workloadResources = append(workloadResources, WorkloadResource{
						Object: obj,
						Type:   resourceType,
						Name:   obj.GetName(),
					})
				}
			}
		}
	}

	logger.Info("Component deployment completed", "totalDeployed", totalDeployed, "workloadCount", len(workloadResources))

	return workloadResources, nil
}

// deployManifest deploys a single already-decoded manifest to the cluster
func (d *resourceDeployer) deployManifest(ctx context.Context, manifest decodedManifest, owner *operatoralpha1.OVNK8sOperator,
	componentName string) (client.Object, error) {
	logger := log.FromContext(ctx).WithValues("manifest", manifest.FileName)

	obj := manifest.Object

	// Add labels for identification and cleanup
	labels := obj.GetLabels()
	if labels == nil {
		labels = make(map[string]string)
	}
	labels[ManagedByLabel] = ManagedBy
	labels[OwnerLabel] = owner.GetName()
	labels[OwnerNamespaceLabel] = owner.GetNamespace()
	labels[ComponentLabel] = componentName
	obj.SetLabels(labels)

	logger.V(2).Info("Applying labels to resource", "kind", obj.GetKind(), "name", obj.GetName(), "namespace", obj.GetNamespace())

	if err := d.apply(ctx, obj); err != nil {
		return nil, fmt.Errorf("failed to apply resource %s/%s: %w", obj.GetKind(), obj.GetName(), err)
	}

	return obj, nil
}

// apply server-side applies obj with forced ownership, so the object matches
// what the operator renders: edited fields are restored and fields it no
// longer renders are removed.
func (d *resourceDeployer) apply(ctx context.Context, obj *unstructured.Unstructured) error {
	log.FromContext(ctx).Info("Applying resource", "kind", obj.GetKind(), "name", obj.GetName(), "namespace", obj.GetNamespace())
	if err := d.Apply(ctx, client.ApplyConfigurationFromUnstructured(obj),
		client.FieldOwner(FieldManager), client.ForceOwnership); err != nil {
		return fmt.Errorf("apply failed: %w", err)
	}

	return nil
}

// isWorkloadResource checks if the resource type is a main workload that needs validation
func isWorkloadResource(resourceType string) bool {
	switch resourceType {
	case kind.Deployment, kind.DaemonSet, kind.StatefulSet:
		return true
	default:
		return false
	}
}
