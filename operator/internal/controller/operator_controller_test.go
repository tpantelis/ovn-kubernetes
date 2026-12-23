// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package controller_test

import (
	"context"
	"errors"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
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
	Context("component overrides", testComponentOverrides)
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
	GoTracebackEnvVar := corev1.EnvVar{Name: "GOTRACEBACK", Value: "crash"}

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

		daemonSet := t.getDaemonSet(ctx, "ovnkube-node")
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-controller").Env).To(
			ContainElement(GoTracebackEnvVar))

		daemonSet = t.getDaemonSet(ctx, "ovnkube-identity")
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-identity").Env).To(
			ContainElement(GoTracebackEnvVar))

		deployment := t.getDeployment(ctx, "ovnkube-control-plane")
		Expect(getContainer(deployment.Spec.Template.Spec.Containers, "ovnkube-cluster-manager").Env).To(
			ContainElement(GoTracebackEnvVar))
	})
}

func testComponentOverrides() {
	t := newTestContextWithInitialReconcile()

	When("a custom NodePlacement is specified", func() {
		nodePlacement := &operatorv1alpha1.NodePlacement{
			NodeSelector: map[string]string{
				"kubernetes.io/arch": "amd64",
				"kubernetes.io/os":   "linux",
			},
			Affinity: &corev1.Affinity{
				NodeAffinity: &corev1.NodeAffinity{
					RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
						NodeSelectorTerms: []corev1.NodeSelectorTerm{
							{
								MatchExpressions: []corev1.NodeSelectorRequirement{
									{
										Key:      "node-role.kubernetes.io/control-plane",
										Operator: corev1.NodeSelectorOpExists,
									},
								},
							},
						},
					},
				},
			},
			Tolerations: []corev1.Toleration{
				{
					Key:      "node.kubernetes.io/not-ready",
					Operator: corev1.TolerationOpExists,
					Effect:   corev1.TaintEffectNoExecute,
				},
			},
		}

		BeforeEach(func() {
			t.ovnK8sOperator.Spec.Components = &operatorv1alpha1.ComponentsSpec{
				OVNKubeNode: &operatorv1alpha1.OptionalComponentSpec{
					ComponentSpec: operatorv1alpha1.ComponentSpec{
						NodePlacement: nodePlacement,
					},
				},
				OVNKubeIdentity: &operatorv1alpha1.OptionalComponentSpec{
					ComponentSpec: operatorv1alpha1.ComponentSpec{
						NodePlacement: nodePlacement,
					},
				},
				OVNKubeControlPlane: &operatorv1alpha1.ControlPlaneSpec{
					ComponentSpec: operatorv1alpha1.ComponentSpec{
						NodePlacement: nodePlacement,
					},
				},
			}
		})

		verifyNodePlacement := func(podSpec *corev1.PodSpec) {
			Expect(podSpec.NodeSelector).To(Equal(nodePlacement.NodeSelector))
			Expect(podSpec.Affinity).To(Equal(nodePlacement.Affinity))
			Expect(podSpec.Tolerations).To(Equal(nodePlacement.Tolerations))
		}

		It("should render it", func(ctx context.Context) {
			verifyNodePlacement(&t.getDaemonSet(ctx, "ovnkube-node").Spec.Template.Spec)
			verifyNodePlacement(&t.getDaemonSet(ctx, "ovnkube-identity").Spec.Template.Spec)
			verifyNodePlacement(&t.getDeployment(ctx, "ovnkube-control-plane").Spec.Template.Spec)
		})
	})

	When("custom Logging is specified", func() {
		logConfig := &operatorv1alpha1.LogConfig{
			Level:          new(int32(9)),
			FileMaxSize:    new(int32(1234)),
			FileMaxBackups: new(int32(19)),
			FileMaxAge:     new(int32(11)),
		}

		BeforeEach(func() {
			t.ovnK8sOperator.Spec.Components = &operatorv1alpha1.ComponentsSpec{
				OVNKubeNode: &operatorv1alpha1.OptionalComponentSpec{
					ComponentSpec: operatorv1alpha1.ComponentSpec{
						Logging: logConfig,
					},
				},
				OVNKubeControlPlane: &operatorv1alpha1.ControlPlaneSpec{
					ComponentSpec: operatorv1alpha1.ComponentSpec{
						Logging: logConfig,
					},
				},
			}
		})

		verifyLogging := func(podSpec *corev1.PodSpec, name string) {
			Expect(getContainer(podSpec.Containers, name).Env).To(SatisfyAll(
				ContainElement(corev1.EnvVar{Name: "OVNKUBE_LOGLEVEL", Value: strconv.Itoa(int(*logConfig.Level))}),
				ContainElement(corev1.EnvVar{Name: "OVNKUBE_LOGFILE_MAXSIZE", Value: strconv.Itoa(int(*logConfig.FileMaxSize))}),
				ContainElement(corev1.EnvVar{Name: "OVNKUBE_LOGFILE_MAXBACKUPS", Value: strconv.Itoa(int(*logConfig.FileMaxBackups))}),
				ContainElement(corev1.EnvVar{Name: "OVNKUBE_LOGFILE_MAXAGE", Value: strconv.Itoa(int(*logConfig.FileMaxAge))}),
			))
		}

		It("should render it", func(ctx context.Context) {
			verifyLogging(&t.getDaemonSet(ctx, "ovnkube-node").Spec.Template.Spec, "ovnkube-controller")
			verifyLogging(&t.getDeployment(ctx, "ovnkube-control-plane").Spec.Template.Spec, "ovnkube-cluster-manager")
		})
	})

	When("the OVNKubeIdentity component is disabled", func() {
		BeforeEach(func() {
			t.ovnK8sOperator.Spec.Components = &operatorv1alpha1.ComponentsSpec{
				OVNKubeIdentity: &operatorv1alpha1.OptionalComponentSpec{
					Enabled: new(false),
				},
			}
		})

		It("should not deploy it and its associated components", func(ctx context.Context) {
			t.assertResourceNotFound(ctx, "ovnkube-identity", resourceNamespace, &appsv1.DaemonSet{})

			Expect(getContainer(t.getDaemonSet(ctx, "ovnkube-node").Spec.Template.Spec.Containers, "ovnkube-controller").Env).To(
				ContainElement(corev1.EnvVar{Name: "OVN_ENABLE_OVNKUBE_IDENTITY", Value: boolStr(false)}))

			Expect(getResource(ctx, t.ctrlClient, "ovnkube-node-configmaps", &rbacv1.RoleBinding{}).Subjects).NotTo(ContainElement(
				SatisfyAll(
					HaveField("APIGroup", "rbac.authorization.k8s.io"),
					HaveField("Name", "system:ovn-nodes"),
					HaveField("Kind", "Group"))))

			Expect(getClusterResource(ctx, t.ctrlClient, "ovnkube-node", &rbacv1.ClusterRoleBinding{}).Subjects).NotTo(ContainElement(
				SatisfyAll(
					HaveField("APIGroup", "rbac.authorization.k8s.io"),
					HaveField("Name", "system:ovn-nodes"),
					HaveField("Kind", "Group"))))
		})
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
