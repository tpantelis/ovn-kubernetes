// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package controller_test

import (
	"context"
	"errors"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	runtime "k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/controller"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Operator Controller", func() {
	Context("reconciliation", testReconciliation)
	Context("reconciliation errors", testErrors)
	When("no features are enabled", testNoFeaturesEnabled)
	When("optional settings are specified in the OVNK8sOperatorSpec", testOptionalSettings)
	When("the UserDefinedNetworks feature is enabled", testUserDefinedNetworksFeature)
	When("the RouteAdvertisements feature is enabled", testRouteAdvertisementsFeature)
	When("the EVPN feature is enabled", testEVPNFeature)
	When("the NoOverlay feature is enabled", testNoOverlayFeature)
	When("the Egress IP feature is enabled", testEgressIPFeature)
	When("the Egress Firewall feature is enabled", testEgressFirewallFeature)
	When("the Egress Qos feature is enabled", testEgressQosFeature)
	When("the Egress Service feature is enabled", testEgressServiceFeature)
	When("the NetworkPolicy Admin feature is enabled", testNetworkPolicyAdminFeature)
	When("the NetworkPolicy ICMP feature is enabled", testNetworkPolicyICMPFeature)
	When("the HybridOverlay feature is enabled", testHybridOverlayFeature)
	When("the MultiExternalGateway feature is enabled", testMultiExternalGatewayFeature)
	When("the PersistentIPs feature is enabled", testPersistentIPsFeature)
	When("the DNSNameResolver feature is enabled", testDNSNameResolverFeature)
	When("the NetworkQoS feature is enabled", testNetworkQoSFeature)
	When("the Multicast feature is enabled", testMulticastFeature)
	When("the ServiceTemplateSupport feature is enabled", testServiceTemplateSupportFeature)
	When("the LFlowCache feature is enabled", testLFlowCacheFeature)
})

func testReconciliation() {
	t := newTestContext()

	It("should add the cleanup finalizer", func(ctx context.Context) {
		// The first reconcile adds the cleanup finalizer and requeues.
		result, err := t.doReconcile(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(BeNumerically(">", 0))

		ovnK8sOperator := t.getOVNK8sOperator(ctx)
		Expect(controllerutil.ContainsFinalizer(ovnK8sOperator, controller.OVNK8sOperatorFinalizer)).To(BeTrue())
	})

	It("should clean up the deployed resources when the CR is deleted", func(ctx context.Context) {
		t.assertReconcileSuccess(ctx)
		t.assertReconcileSuccess(ctx)

		Expect(t.ctrlClient.Delete(ctx, t.getOVNK8sOperator(ctx))).To(Succeed())
		t.assertReconcileSuccess(ctx)

		t.assertResourceNotFound(ctx, "ovnkube-control-plane", resourceNamespace, &appsv1.Deployment{})
		t.assertResourceNotFound(ctx, "ovnkube-node", resourceNamespace, &appsv1.DaemonSet{})
		t.assertResourceNotFound(ctx, "ovnkube-config", resourceNamespace, &corev1.ConfigMap{})

		err := t.ctrlClient.Get(ctx, t.resourceNamespacedName, &operatorv1alpha1.OVNK8sOperator{})
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "expected the CR to be gone after cleanup")
	})
}

func testNoFeaturesEnabled() {
	t := newTestContextWithInitialReconcile()

	It("should deploy the default resources", func(ctx context.Context) {
		t.verifyControlPlaneResources(ctx)
		t.verifyDefaultOVNKubeNodeResources(ctx)
		t.verifyDefaultOVNKubeIdentityResources(ctx)
		t.verifyDefaultGlobalResources(ctx)
	})
}

func testOptionalSettings() {
	t := newTestContextWithInitialReconcile()

	BeforeEach(func() {
		t.ovnK8sOperator.Spec.V4JoinSubnet = "100.64.0.0/16"
		t.ovnK8sOperator.Spec.V6JoinSubnet = "fd98::/64"
		t.ovnK8sOperator.Spec.EmptyLbEvents = new(true)
		t.ovnK8sOperator.Spec.EnableCoredump = new(true)
		t.ovnK8sOperator.Spec.Interconnect = &operatorv1alpha1.InterconnectSpec{
			V4TransitSwitchSubnet: "100.65.0.0/16",
			V6TransitSwitchSubnet: "fd99::/64",
		}
	})

	It("should render the settings", func(ctx context.Context) {
		Expect(t.getOVNKubeConf(ctx)).To(SatisfyAll(
			ContainSubstring(boolConfig("ovn-empty-lb-events", true)),
			ContainSubstring("v4-join-subnet="+t.ovnK8sOperator.Spec.V4JoinSubnet),
			ContainSubstring("v6-join-subnet="+t.ovnK8sOperator.Spec.V6JoinSubnet),
			ContainSubstring("v4-transit-subnet="+t.ovnK8sOperator.Spec.Interconnect.V4TransitSwitchSubnet),
			ContainSubstring("v6-transit-subnet="+t.ovnK8sOperator.Spec.Interconnect.V6TransitSwitchSubnet),
		))

		daemonSet := getResource(ctx, t.ctrlClient, "ovnkube-node", &appsv1.DaemonSet{})
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-controller").Env).To(
			ContainElement(corev1.EnvVar{Name: "GOTRACEBACK", Value: "crash"}))

		daemonSet = getResource(ctx, t.ctrlClient, "ovnkube-identity", &appsv1.DaemonSet{})
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-identity").Env).To(
			ContainElement(corev1.EnvVar{Name: "GOTRACEBACK", Value: "crash"}))

		deployment := getResource(ctx, t.ctrlClient, "ovnkube-control-plane", &appsv1.Deployment{})
		Expect(getContainer(deployment.Spec.Template.Spec.Containers, "ovnkube-cluster-manager").Env).To(
			ContainElement(corev1.EnvVar{Name: "GOTRACEBACK", Value: "crash"}))
	})
}

func testErrors() {
	t := newTestContext()

	When("the OVNK8sOperator does not exist", func() {
		BeforeEach(func() {
			t.ovnK8sOperator = nil
		})

		It("should succeed", func(ctx context.Context) {
			result, err := t.doReconcile(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeZero())
		})
	})

	When("OVNK8sOperator retrieval fails", func() {
		BeforeEach(func() {
			t.clientBuilder = t.clientBuilder.WithInterceptorFuncs(interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if _, ok := obj.(*operatorv1alpha1.OVNK8sOperator); ok {
						return errors.New("simulated OVNK8sOperator retrieval failure")
					}
					return c.Get(ctx, key, obj, opts...)
				},
			})
		})

		It("should return an error", func(ctx context.Context) {
			_, err := t.doReconcile(ctx)
			Expect(err).To(HaveOccurred())
		})
	})

	When("adding the finalizer fails", func() {
		BeforeEach(func() {
			t.clientBuilder = t.clientBuilder.WithInterceptorFuncs(interceptor.Funcs{
				Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
					if _, ok := obj.(*operatorv1alpha1.OVNK8sOperator); ok {
						return errors.New("simulated OVNK8sOperator update failure")
					}
					return c.Update(ctx, obj, opts...)
				},
			})
		})

		It("should return an error", func(ctx context.Context) {
			_, err := t.doReconcile(ctx)
			Expect(err).To(HaveOccurred())
		})
	})

	When("resource apply fails", func() {
		BeforeEach(func() {
			t.clientBuilder = t.clientBuilder.WithInterceptorFuncs(interceptor.Funcs{
				Apply: func(_ context.Context, _ client.WithWatch, _ runtime.ApplyConfiguration, _ ...client.ApplyOption) error {
					return errors.New("simulated apply failure")
				},
			})
		})

		It("should return an error", func(ctx context.Context) {
			t.assertReconcileSuccess(ctx)

			_, err := t.doReconcile(ctx)
			Expect(err).To(HaveOccurred())
		})
	})

	When("resource deletion fails on cleanup", func() {
		BeforeEach(func() {
			t.clientBuilder = t.clientBuilder.WithInterceptorFuncs(interceptor.Funcs{
				Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
					if _, ok := obj.(*operatorv1alpha1.OVNK8sOperator); !ok {
						return errors.New("simulated delete failure")
					}
					return c.Delete(ctx, obj, opts...)
				},
			})
		})

		It("should requeue", func(ctx context.Context) {
			t.assertReconcileSuccess(ctx)
			t.assertReconcileSuccess(ctx)

			Expect(t.ctrlClient.Delete(ctx, t.getOVNK8sOperator(ctx))).To(Succeed())

			result, err := t.doReconcile(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))
		})
	})
}
