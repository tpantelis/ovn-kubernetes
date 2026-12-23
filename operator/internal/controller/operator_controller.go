// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors

package controller

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/defaults"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/deployer"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/render"
)

const (
	// TemplatesDir is the directory containing the operator's manifest
	// templates, relative to the working directory the operator runs in.
	TemplatesDir = "./templates"

	// OVNK8sOperatorFinalizer makes the CR deletion wait until the deployed
	// resources are cleaned up.
	OVNK8sOperatorFinalizer = "ovnk8s-operator.ovn.org/cleanup"
)

// OperatorReconciler reconciles an OVNK8sOperator object
type OperatorReconciler struct {
	client.Client
	Scheme           *runtime.Scheme
	EmbeddedConfig   *defaults.EmbeddedConfig
	TemplateRenderer *render.TemplateRenderer
	ResourceDeployer deployer.Interface
}

// The deployer server-side applies, lists for cleanup, and deletes the kinds
// the templates render, so the manager role must grant full access to all of
// them. bind and escalate on the RBAC kinds are required because the operator
// creates Roles and bindings granting OVN-Kubernetes permissions the operator
// itself does not hold; without them the API server rejects the create as
// privilege escalation. Access to the OVNK8sOperator CR itself is granted by
// the manager-cr-role Role in the operator namespace, not here.
// +kubebuilder:rbac:groups="",resources=configmaps;serviceaccounts,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apps,resources=deployments;daemonsets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=roles;rolebindings;clusterroles;clusterrolebindings,verbs=get;list;watch;create;update;patch;delete;bind;escalate
// +kubebuilder:rbac:groups=admissionregistration.k8s.io,resources=validatingadmissionpolicies;validatingadmissionpolicybindings;validatingwebhookconfigurations,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=k8s.ovn.org,resources=routeadvertisements,verbs=get;list;watch;create;update;patch;delete
// The operator will install and manage the OVN-Kubernetes CRDs.
// +kubebuilder:rbac:groups=apiextensions.k8s.io,resources=customresourcedefinitions,verbs=get;list;watch;create;update;patch;delete

// Reconcile renders the templates for all components of the OVNK8sOperator
// CR and deploys them.
func (r *OperatorReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx).WithValues("ovnk8sOperator", req.Name, "namespace", req.Namespace)

	ovnk8sOperator, err := r.fetchOVNK8sOperator(ctx, req)
	if err != nil {
		if apierrors.IsNotFound(err) {
			logger.V(1).Info("OVNK8sOperator resource not found, ignoring since object must be deleted")
			return ctrl.Result{}, nil
		}

		logger.Error(err, "Failed to get OVNK8sOperator")
		return ctrl.Result{}, err
	}

	if !ovnk8sOperator.DeletionTimestamp.IsZero() {
		return r.handleDeletion(ctx, ovnk8sOperator)
	}

	if !controllerutil.ContainsFinalizer(ovnk8sOperator, OVNK8sOperatorFinalizer) {
		logger.V(1).Info("Adding finalizer to OVNK8sOperator")

		controllerutil.AddFinalizer(ovnk8sOperator, OVNK8sOperatorFinalizer)
		if err := r.Update(ctx, ovnk8sOperator); err != nil {
			return ctrl.Result{}, fmt.Errorf("failed to add finalizer: %w", err)
		}

		// Requeue so the next reconcile works from the updated object
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	logger.Info("Reconciling OVNK8sOperator", "version", r.EmbeddedConfig.Version, "components", len(r.EmbeddedConfig.Components))

	componentManifests, err := r.TemplateRenderer.RenderAllTemplates(ovnk8sOperator, render.RenderOptions{})
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to render component templates: %w", err)
	}

	if err := r.deployComponents(ctx, ovnk8sOperator, componentManifests); err != nil {
		return ctrl.Result{}, err
	}

	logger.Info("OVNK8sOperator reconciliation completed successfully")

	return ctrl.Result{}, nil
}

// fetchOVNK8sOperator retrieves the OVNK8sOperator resource
func (r *OperatorReconciler) fetchOVNK8sOperator(ctx context.Context, req ctrl.Request) (*operatorv1alpha1.OVNK8sOperator, error) {
	var ovnk8sOperator operatorv1alpha1.OVNK8sOperator
	if err := r.Get(ctx, req.NamespacedName, &ovnk8sOperator); err != nil {
		return nil, fmt.Errorf("failed to get OVNK8sOperator: %w", err)
	}
	return &ovnk8sOperator, nil
}

// deployComponents deploys each rendered component group. The groups arrive
// ordered by the renderer — global first, then the resolved components in
// embedded-config order, which satisfies the declared dependsOn edges.
func (r *OperatorReconciler) deployComponents(ctx context.Context, ovnk8sOperator *operatorv1alpha1.OVNK8sOperator,
	componentManifests []*render.ComponentManifest) error {
	logger := log.FromContext(ctx)

	for _, comp := range componentManifests {
		logger.V(1).Info("Deploying component", "component", comp.Name, "manifestCount", len(comp.Manifests))

		if _, err := r.ResourceDeployer.DeployComponentManifests(ctx, comp.Name, comp.Manifests, ovnk8sOperator); err != nil {
			return fmt.Errorf("failed to deploy component %s: %w", comp.Name, err)
		}
	}

	return nil
}

// handleDeletion cleans up the resources the OVNK8sOperator deployed, then
// removes the finalizer so the CR deletion can complete.
func (r *OperatorReconciler) handleDeletion(ctx context.Context, ovnk8sOperator *operatorv1alpha1.OVNK8sOperator) (ctrl.Result, error) {
	logger := log.FromContext(ctx).WithValues("ovnk8sOperator", ovnk8sOperator.Name)

	if !controllerutil.ContainsFinalizer(ovnk8sOperator, OVNK8sOperatorFinalizer) {
		return ctrl.Result{}, nil
	}

	logger.Info("Starting resource cleanup")
	if err := r.ResourceDeployer.CleanupResources(ctx, ovnk8sOperator); err != nil {
		logger.Error(err, "Failed to cleanup resources, will retry")
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}

	logger.Info("Resource cleanup completed, removing finalizer")
	controllerutil.RemoveFinalizer(ovnk8sOperator, OVNK8sOperatorFinalizer)
	if err := r.Update(ctx, ovnk8sOperator); err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to remove finalizer: %w", err)
	}

	logger.Info("OVNK8sOperator cleanup completed successfully")
	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *OperatorReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// Load embedded config (versions, images, dependencies) — fail fast if invalid
	if r.EmbeddedConfig == nil {
		embeddedConfig, err := defaults.LoadEmbeddedConfig()
		if err != nil {
			return fmt.Errorf("failed to load embedded config: %w", err)
		}
		r.EmbeddedConfig = embeddedConfig
	}

	if r.TemplateRenderer == nil {
		r.TemplateRenderer = render.NewTemplateRenderer(TemplatesDir, r.EmbeddedConfig)
	}

	if r.ResourceDeployer == nil {
		r.ResourceDeployer = deployer.New(mgr.GetClient(), mgr.GetScheme())
	}

	if err := ctrl.NewControllerManagedBy(mgr).
		For(&operatorv1alpha1.OVNK8sOperator{}).
		WithEventFilter(predicate.GenerationChangedPredicate{}).
		Named("ovnk8s-operator").
		Complete(r); err != nil {
		return fmt.Errorf("unable to create controller manager: %w", err)
	}

	return nil
}
