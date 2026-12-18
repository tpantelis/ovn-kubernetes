// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package controller_test

import (
	"context"

	admissionregv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/kind"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func testUserDefinedNetworksFeature() {
	t := newTestContextWithInitialReconcile()

	BeforeEach(func() {
		t.ovnK8sOperator.Spec.FeatureGates = &operatorv1alpha1.FeatureGates{
			UserDefinedNetworks: &operatorv1alpha1.UserDefinedNetworksSpec{
				FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
			},
		}
	})

	It("should deploy the feature components", func(ctx context.Context) {
		Expect(t.getOVNKubeConf(ctx)).To(SatisfyAll(
			ContainSubstring(boolConfig("enable-multi-network", true)),
			ContainSubstring(boolConfig("enable-multi-networkpolicy", true)),
			ContainSubstring(boolConfig("enable-network-segmentation", true)),
			ContainSubstring(boolConfig("enable-network-connect", false)),
			ContainSubstring(boolConfig("enable-preconfigured-udn-addresses", false)),
			ContainSubstring(boolConfig("enable-dynamic-udn-allocation", false)),
			ContainSubstring(boolConfig("enable-uplink", false)),
			Not(ContainSubstring("advertised-udn-isolation-mode=")),
			Not(ContainSubstring("udn-deletion-grace-period=")),
		))

		clusterRole := getClusterResource(ctx, t.ctrlClient, "ovnkube-cluster-manager", &rbacv1.ClusterRole{})
		Expect(clusterRole.Rules).To(ContainElement(SatisfyAll(
			HaveField("APIGroups", ContainElement(discovery.GroupName)),
			HaveField("Resources", ContainElement("endpointslices")),
			HaveField("Verbs", ContainElement("create")))))

		// Gated by the NetworkConnect feature
		Expect(clusterRole.Rules).NotTo(ContainElement(SatisfyAll(
			HaveField("APIGroups", ContainElement("k8s.ovn.org")),
			HaveField("Resources", ContainElement("clusternetworkconnects")))))

		// Gated by the PreconfiguredAddresses feature
		t.assertResourceNotFound(ctx, "default-network-annotation", "", &admissionregv1.ValidatingAdmissionPolicy{})
		t.assertResourceNotFound(ctx, "default-network-annotation-binding", "",
			&admissionregv1.ValidatingAdmissionPolicyBinding{})

		// Gated by the NetworkConnect feature
		t.assertResourceNotFound(ctx, "cnc-annotation-validation", "", &admissionregv1.ValidatingAdmissionPolicy{})
		t.assertResourceNotFound(ctx, "cnc-annotation-validation-binding", "",
			&admissionregv1.ValidatingAdmissionPolicyBinding{})
	})

	Context("and the PreconfiguredAddresses feature is enabled", func() {
		BeforeEach(func() {
			t.ovnK8sOperator.Spec.FeatureGates.UserDefinedNetworks.PreconfiguredAddresses = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
		})

		It("should deploy the feature components", func(ctx context.Context) {
			Expect(t.getOVNKubeConf(ctx)).To(SatisfyAll(
				ContainSubstring(boolConfig("enable-preconfigured-udn-addresses", true)),
			))

			getClusterResource(ctx, t.ctrlClient, "default-network-annotation", &admissionregv1.ValidatingAdmissionPolicy{})
			getClusterResource(ctx, t.ctrlClient, "default-network-annotation-binding",
				&admissionregv1.ValidatingAdmissionPolicyBinding{})
		})
	})

	Context("and the AdvertisedIsolationMode is specified", func() {
		BeforeEach(func() {
			t.ovnK8sOperator.Spec.FeatureGates.UserDefinedNetworks.AdvertisedIsolationMode = "strict"
		})

		It("should render the setting", func(ctx context.Context) {
			Expect(t.getOVNKubeConf(ctx)).To(ContainSubstring("advertised-udn-isolation-mode=strict"))
		})
	})

	Context("and the NetworkConnect feature is enabled", func() {
		BeforeEach(func() {
			t.ovnK8sOperator.Spec.FeatureGates.UserDefinedNetworks.NetworkConnect = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
		})

		It("should deploy the feature components", func(ctx context.Context) {
			Expect(t.getOVNKubeConf(ctx)).To(ContainSubstring(boolConfig("enable-network-connect", true)))

			clusterRole := getClusterResource(ctx, t.ctrlClient, "ovnkube-cluster-manager", &rbacv1.ClusterRole{})
			Expect(clusterRole.Rules).To(ContainElement(SatisfyAll(
				HaveField("APIGroups", ContainElement("k8s.ovn.org")),
				HaveField("Resources", ContainElement("clusternetworkconnects")))))

			getClusterResource(ctx, t.ctrlClient, "cnc-annotation-validation", &admissionregv1.ValidatingAdmissionPolicy{})
			getClusterResource(ctx, t.ctrlClient, "cnc-annotation-validation-binding",
				&admissionregv1.ValidatingAdmissionPolicyBinding{})
		})
	})

	Context("and the Uplink feature is enabled", func() {
		BeforeEach(func() {
			t.ovnK8sOperator.Spec.FeatureGates.UserDefinedNetworks.Uplink = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
		})

		It("should deploy the feature components", func(ctx context.Context) {
			Expect(t.getOVNKubeConf(ctx)).To(ContainSubstring(boolConfig("enable-uplink", true)))
		})
	})

	Context("and the DynamicUDNAllocation feature is enabled", func() {
		BeforeEach(func() {
			t.ovnK8sOperator.Spec.FeatureGates.UserDefinedNetworks.DynamicUDNAllocation = &operatorv1alpha1.DynamicUDNAllocationSpec{
				FeatureGateSpec:     operatorv1alpha1.FeatureGateSpec{Enabled: true},
				DeletionGracePeriod: new(int32(111)),
			}
		})

		It("should deploy the feature components", func(ctx context.Context) {
			Expect(t.getOVNKubeConf(ctx)).To(SatisfyAll(
				ContainSubstring(boolConfig("enable-dynamic-udn-allocation", true)),
				ContainSubstring("udn-deletion-grace-period=111"),
			))
		})
	})
}

func testRouteAdvertisementsFeature() {
	t := newTestContextWithInitialReconcile()

	BeforeEach(func() {
		t.ovnK8sOperator.Spec.FeatureGates = &operatorv1alpha1.FeatureGates{
			Routing: &operatorv1alpha1.RoutingSpec{
				RouteAdvertisements: &operatorv1alpha1.RouteAdvertisementsSpec{
					FeatureGateSpec:         operatorv1alpha1.FeatureGateSpec{Enabled: true},
					AdvertiseDefaultNetwork: new(true),
				},
			},
		}
	})

	It("should deploy the feature components", func(ctx context.Context) {
		Expect(t.getOVNKubeConf(ctx)).To(ContainSubstring(boolConfig("enable-route-advertisements", true)))

		clusterRole := getClusterResource(ctx, t.ctrlClient, "ovnkube-cluster-manager", &rbacv1.ClusterRole{})
		Expect(clusterRole.Rules).To(ContainElements(
			SatisfyAll(
				HaveField("APIGroups", ContainElement("k8s.ovn.org")),
				HaveField("Resources", ContainElement("routeadvertisements"))),
			SatisfyAll(
				HaveField("APIGroups", ContainElement("frrk8s.metallb.io")),
				HaveField("Resources", ContainElement("frrconfigurations"))),
		))

		getClusterResource(ctx, t.ctrlClient, "default", newUnstructured(kind.RouteAdvertisementsGVK))

		daemonSet := getResource(ctx, t.ctrlClient, "ovnkube-node", &appsv1.DaemonSet{})
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "nb-ovsdb").Env).To(
			ContainElement(corev1.EnvVar{Name: "OVN_ROUTE_ADVERTISEMENTS_ENABLE", Value: boolStr(true)}),
		)
	})
}

func testEVPNFeature() {
	testOVNConfigFeatureEnablement("enable-evpn", func(gates *operatorv1alpha1.FeatureGates) {
		gates.Routing = &operatorv1alpha1.RoutingSpec{
			EVPN: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
		}
	})
}

func testNoOverlayFeature() {
	t := newTestContextWithInitialReconcile()

	BeforeEach(func() {
		t.ovnK8sOperator.Spec.FeatureGates = &operatorv1alpha1.FeatureGates{
			NoOverlay: &operatorv1alpha1.NoOverlaySpec{
				FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
			},
		}
	})

	It("should deploy the feature components", func(ctx context.Context) {
		Expect(t.getOVNKubeConf(ctx)).To(SatisfyAll(
			ContainSubstring("transport=\"no-overlay\""),
			ContainSubstring("routing=unmanaged"),
			ContainSubstring("outbound-snat=disabled"),
			ContainSubstring("[no-overlay]"),
			Not(ContainSubstring("as-number=")),
			Not(ContainSubstring("topology=")),
			Not(ContainSubstring("frr-namespace=")),
		))
	})

	Context("and the ManagedRouting feature is enabled", func() {
		BeforeEach(func() {
			t.ovnK8sOperator.Spec.FeatureGates.NoOverlay.ManagedRouting = &operatorv1alpha1.NoOverlayManagedRoutingSpec{
				FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
				ASNumber:        new(uint32(1234)),
				Topology:        "none",
				FrrNamespace:    "frr-namespace",
			}
		})

		It("should deploy the feature components", func(ctx context.Context) {
			Expect(t.getOVNKubeConf(ctx)).To(SatisfyAll(
				ContainSubstring("routing=managed"),
				ContainSubstring("as-number=1234"),
				ContainSubstring("topology=none"),
				ContainSubstring("frr-namespace=frr-namespace"),
			))
		})

		Context("along with RouteAdvertisements enabled", func() {
			BeforeEach(func() {
				t.ovnK8sOperator.Spec.FeatureGates.Routing = &operatorv1alpha1.RoutingSpec{
					RouteAdvertisements: &operatorv1alpha1.RouteAdvertisementsSpec{
						FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
					},
				}
			})

			It("should deploy the feature components", func(ctx context.Context) {
				clusterRole := getClusterResource(ctx, t.ctrlClient, "ovnkube-node", &rbacv1.ClusterRole{})
				Expect(t.ctrlClient.Get(ctx, client.ObjectKey{Name: "ovnkube-node"}, clusterRole)).To(Succeed())

				Expect(clusterRole.Rules).To(ContainElements(
					SatisfyAll(
						HaveField("APIGroups", ContainElement("k8s.ovn.org")),
						HaveField("Resources", ContainElement("routeadvertisements"))),
					SatisfyAll(
						HaveField("APIGroups", ContainElement("frrk8s.metallb.io")),
						HaveField("Resources", ContainElement("frrconfigurations"))),
				))
			})
		})
	})

	Context("and Snat is enabled", func() {
		BeforeEach(func() {
			t.ovnK8sOperator.Spec.FeatureGates.NoOverlay.Snat = new(true)
		})

		It("should enable outbound-snat", func(ctx context.Context) {
			Expect(t.getOVNKubeConf(ctx)).To(ContainSubstring("outbound-snat=enabled"))
		})
	})
}

func testEgressIPFeature() {
	testOVNConfigFeatureEnablement("enable-egress-ip", func(gates *operatorv1alpha1.FeatureGates) {
		gates.Egress = &operatorv1alpha1.EgressSpec{
			IP: &operatorv1alpha1.EgressIPSpec{
				FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
				HealthCheckPort: new(int32(2800)),
			},
		}
	}, func(ctx context.Context, t *TestContext) {
		deployment := getResource(ctx, t.ctrlClient, "ovnkube-control-plane", &appsv1.Deployment{})
		Expect(getContainer(deployment.Spec.Template.Spec.Containers, "ovnkube-cluster-manager").Env).To(
			ContainElement(corev1.EnvVar{Name: "OVN_EGRESSIP_ENABLE", Value: boolStr(true)}),
		)

		daemonSet := getResource(ctx, t.ctrlClient, "ovnkube-node", &appsv1.DaemonSet{})
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-controller").Env).To(
			ContainElement(corev1.EnvVar{Name: "OVN_EGRESSIP_ENABLE", Value: boolStr(true)}),
		)
	})
}

func testEgressFirewallFeature() {
	testOVNConfigFeatureEnablement("enable-egress-firewall", func(gates *operatorv1alpha1.FeatureGates) {
		gates.Egress = &operatorv1alpha1.EgressSpec{
			Firewall: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
		}
	})
}

func testEgressQosFeature() {
	testOVNConfigFeatureEnablement("enable-egress-qos", func(gates *operatorv1alpha1.FeatureGates) {
		gates.Egress = &operatorv1alpha1.EgressSpec{
			Qos: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
		}
	})
}

func testEgressServiceFeature() {
	testOVNConfigFeatureEnablement("enable-egress-service", func(gates *operatorv1alpha1.FeatureGates) {
		gates.Egress = &operatorv1alpha1.EgressSpec{
			Service: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
		}
	})
}

func testNetworkPolicyAdminFeature() {
	testOVNConfigFeatureEnablement("enable-admin-network-policy", func(gates *operatorv1alpha1.FeatureGates) {
		gates.NetworkPolicy = &operatorv1alpha1.NetworkPolicySpec{
			Admin: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
		}
	})
}

func testNetworkPolicyICMPFeature() {
	testOVNConfigFeatureEnablement("allow-icmp-network-policy", func(gates *operatorv1alpha1.FeatureGates) {
		gates.NetworkPolicy = &operatorv1alpha1.NetworkPolicySpec{
			ICMP: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
		}
	})
}

func testHybridOverlayFeature() {
	t := newTestContextWithInitialReconcile()

	BeforeEach(func() {
		t.ovnK8sOperator.Spec.FeatureGates = &operatorv1alpha1.FeatureGates{
			HybridOverlay: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
		}
	})

	It("should deploy the feature components", func(ctx context.Context) {
		Expect(t.getOVNKubeConf(ctx)).To(MatchRegexp(`\[hybridoverlay\]\s*enabled=true`))

		validatingAdmissionPolicy := getClusterResource(ctx, t.ctrlClient, "ovn-controller-owned-node-annotations",
			&admissionregv1.ValidatingAdmissionPolicy{})

		clusterManager := "system:serviceaccount:" + resourceNamespace + ":ovnkube-cluster-manager"
		Expect(variableExpression(validatingAdmissionPolicy, "annotationOwners")).To(
			MatchRegexp(`"k8s\.ovn\.org/hybrid-overlay-node-subnet":\s*\["` + clusterManager + `"\]`))

		daemonSet := getResource(ctx, t.ctrlClient, "ovnkube-identity", &appsv1.DaemonSet{})
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-identity").Env).To(
			ContainElement(corev1.EnvVar{Name: "OVN_HYBRID_OVERLAY_ENABLE", Value: boolStr(true)}))
	})
}

func testMultiExternalGatewayFeature() {
	testOVNConfigFeatureEnablement("enable-multi-external-gateway", func(gates *operatorv1alpha1.FeatureGates) {
		gates.MultiExternalGateway = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
	})
}

func testPersistentIPsFeature() {
	testOVNConfigFeatureEnablement("enable-persistent-ips", func(gates *operatorv1alpha1.FeatureGates) {
		gates.PersistentIPs = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
	})
}

func testDNSNameResolverFeature() {
	testOVNConfigFeatureEnablement("enable-dns-name-resolver", func(gates *operatorv1alpha1.FeatureGates) {
		gates.DNSNameResolver = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
	}, func(ctx context.Context, t *TestContext) {
		clusterRole := getClusterResource(ctx, t.ctrlClient, "ovnkube-node", &rbacv1.ClusterRole{})
		Expect(clusterRole.Rules).To(ContainElement(SatisfyAll(
			HaveField("APIGroups", ContainElement("network.openshift.io")),
			HaveField("Resources", ContainElement("dnsnameresolvers")))))

		clusterRole = getClusterResource(ctx, t.ctrlClient, "ovnkube-cluster-manager", &rbacv1.ClusterRole{})
		Expect(clusterRole.Rules).To(ContainElement(SatisfyAll(
			HaveField("APIGroups", ContainElement("network.openshift.io")),
			HaveField("Resources", ContainElement("dnsnameresolvers")))))
	})
}

func testNetworkQoSFeature() {
	testOVNConfigFeatureEnablement("enable-network-qos", func(gates *operatorv1alpha1.FeatureGates) {
		gates.NetworkQoS = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
	})
}

func testMulticastFeature() {
	t := newTestContextWithInitialReconcile()

	BeforeEach(func() {
		t.ovnK8sOperator.Spec.FeatureGates = &operatorv1alpha1.FeatureGates{
			Multicast: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
		}
	})

	It("should deploy the feature components", func(ctx context.Context) {
		deployment := getResource(ctx, t.ctrlClient, "ovnkube-control-plane", &appsv1.Deployment{})
		Expect(getContainer(deployment.Spec.Template.Spec.Containers, "ovnkube-cluster-manager").Env).To(SatisfyAll(
			ContainElement(corev1.EnvVar{Name: "OVN_MULTICAST_ENABLE", Value: boolStr(true)}),
		))

		daemonSet := getResource(ctx, t.ctrlClient, "ovnkube-node", &appsv1.DaemonSet{})
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-controller").Env).To(SatisfyAll(
			ContainElement(corev1.EnvVar{Name: "OVN_MULTICAST_ENABLE", Value: boolStr(true)}),
		))
	})
}

func testServiceTemplateSupportFeature() {
	testOVNConfigFeatureEnablement("enable-svc-template-support", func(gates *operatorv1alpha1.FeatureGates) {
		gates.ServiceTemplateSupport = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
	}, func(ctx context.Context, t *TestContext) {
		daemonSet := getResource(ctx, t.ctrlClient, "ovnkube-node", &appsv1.DaemonSet{})
		Expect(getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-controller").Env).To(
			ContainElement(corev1.EnvVar{Name: "OVN_ENABLE_SVC_TEMPLATE_SUPPORT", Value: boolStr(true)}))
	})
}

func testLFlowCacheFeature() {
	testOVNConfigFeatureEnablement("enable-lflow-cache", func(gates *operatorv1alpha1.FeatureGates) {
		gates.LFlowCache = &operatorv1alpha1.LFlowCacheSpec{
			FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
			CacheLimit:      new(int32(100)),
			CacheLimitKb:    new(int32(1048)),
		}
	}, func(ctx context.Context, t *TestContext) {
		Expect(t.getOVNKubeConf(ctx)).To(SatisfyAll(
			ContainSubstring("lflow-cache-limit=100"),
			ContainSubstring("lflow-cache-limit-kb=1048"),
		))
	})
}

func testOVNConfigFeatureEnablement(configEnablementName string, enableFeature func(gates *operatorv1alpha1.FeatureGates),
	additionalChecks ...func(ctx context.Context, t *TestContext)) {
	t := newTestContextWithInitialReconcile()

	BeforeEach(func() {
		t.ovnK8sOperator.Spec.FeatureGates = &operatorv1alpha1.FeatureGates{}
		enableFeature(t.ovnK8sOperator.Spec.FeatureGates)
	})

	It("should enable the feature component", func(ctx context.Context) {
		Expect(t.getOVNKubeConf(ctx)).To(ContainSubstring(boolConfig(configEnablementName, true)))

		for _, f := range additionalChecks {
			f(ctx, t)
		}
	})
}
