// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package controller_test

import (
	"context"
	"slices"
	"strconv"
	"testing"

	admissionregv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/controller"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/defaults"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/deployer"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/kind"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/render"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const (
	resourceNamespace = "resource-namespace"

	// TestTemplatesDir points at the operator's real templates from this
	// package's directory.
	TestTemplatesDir = "../../templates"
)

// These tests use Ginkgo (BDD-style Go testing framework). Refer to
// http://onsi.github.io/ginkgo/ to learn more about Ginkgo.

func TestControllers(t *testing.T) {
	RegisterFailHandler(Fail)

	// Pass zap.UseDevMode(true) to enable debug (V(1)) logging
	ctrl.SetLogger(zap.New(zap.WriteTo(GinkgoWriter)))
	RunSpecs(t, "Controller Suite")
}

var _ = BeforeSuite(func() {
	utilruntime.Must(operatorv1alpha1.AddToScheme(scheme.Scheme))
})

type TestContext struct {
	ctrlClient             client.Client
	clientBuilder          *fake.ClientBuilder
	reconciler             *controller.OperatorReconciler
	resourceNamespacedName types.NamespacedName
	ovnK8sOperator         *operatorv1alpha1.OVNK8sOperator
}

func newTestContext() *TestContext {
	t := &TestContext{}

	BeforeEach(func() {
		t.resourceNamespacedName = types.NamespacedName{
			Name:      operatorv1alpha1.SingletonName,
			Namespace: "operator-namespace",
		}

		t.ovnK8sOperator = &operatorv1alpha1.OVNK8sOperator{
			ObjectMeta: metav1.ObjectMeta{
				Name:      t.resourceNamespacedName.Name,
				Namespace: t.resourceNamespacedName.Namespace,
			},
			Spec: operatorv1alpha1.OVNK8sOperatorSpec{
				DeploymentMode:       operatorv1alpha1.DeploymentModeStandard,
				Namespace:            resourceNamespace,
				K8sAPIServer:         "https://10.0.0.1:6443",
				PodNetworks:          []operatorv1alpha1.PodNetworkEntry{{CIDR: "10.244.0.0/16", HostPrefix: 24}},
				ServiceNetworks:      []string{"10.96.0.0/12"},
				MTU:                  1400,
				GatewayMode:          operatorv1alpha1.GatewayModeShared,
				HostNetworkNamespace: "ovn-host-network",
			},
		}

		t.clientBuilder = fake.NewClientBuilder().WithScheme(scheme.Scheme)
	})

	JustBeforeEach(func(ctx context.Context) {
		t.ctrlClient = t.clientBuilder.Build()

		embeddedConfig, err := defaults.LoadEmbeddedConfig()
		Expect(err).To(Succeed())

		t.reconciler = &controller.OperatorReconciler{
			Client:           t.ctrlClient,
			Scheme:           scheme.Scheme,
			EmbeddedConfig:   embeddedConfig,
			TemplateRenderer: render.NewTemplateRenderer(TestTemplatesDir, embeddedConfig),
			ResourceDeployer: deployer.New(t.ctrlClient, scheme.Scheme),
		}

		if t.ovnK8sOperator != nil {
			Expect(t.ctrlClient.Create(ctx, t.ovnK8sOperator)).To(Succeed())
		}
	})

	return t
}

func newTestContextWithInitialReconcile() *TestContext {
	t := newTestContext()

	JustBeforeEach(func(ctx context.Context) {
		t.assertReconcileSuccess(ctx)
		t.assertReconcileSuccess(ctx)
	})

	return t
}

func (t *TestContext) getOVNK8sOperator(ctx context.Context) *operatorv1alpha1.OVNK8sOperator {
	resource := &operatorv1alpha1.OVNK8sOperator{}
	Expect(t.ctrlClient.Get(ctx, t.resourceNamespacedName, resource)).To(Succeed())
	return resource
}

func (t *TestContext) doReconcile(ctx context.Context) (ctrl.Result, error) {
	return t.reconciler.Reconcile(ctx, reconcile.Request{
		NamespacedName: t.resourceNamespacedName,
	})
}

func (t *TestContext) assertReconcileSuccess(ctx context.Context) {
	_, err := t.doReconcile(ctx)
	Expect(err).NotTo(HaveOccurred())
}

func (t *TestContext) assertResourceNotFound(ctx context.Context, name, ns string, obj client.Object) {
	err := t.ctrlClient.Get(ctx, types.NamespacedName{
		Name:      name,
		Namespace: ns,
	}, obj)
	Expect(apierrors.IsNotFound(err)).To(BeTrue())
}

func (t *TestContext) getOVNKubeConf(ctx context.Context) string {
	configMap := getResource(ctx, t.ctrlClient, "ovnkube-config", &corev1.ConfigMap{})
	Expect(configMap.Data).To(HaveKey("ovnkube.conf"))
	return configMap.Data["ovnkube.conf"]
}

func (t *TestContext) verifyDefaultGlobalResources(ctx context.Context) {
	Expect(t.getOVNKubeConf(ctx)).To(SatisfyAll(
		ContainSubstring(`mtu="1400"`),
		ContainSubstring(`cluster-subnets="10.244.0.0/16/24"`),
		ContainSubstring(`apiserver="`+t.ovnK8sOperator.Spec.K8sAPIServer+`"`),
		ContainSubstring(`service-cidrs="10.96.0.0/12"`),
		ContainSubstring(`ovn-config-namespace="`+resourceNamespace+`"`),
		ContainSubstring("mode="+string(t.ovnK8sOperator.Spec.GatewayMode)),
		ContainSubstring(boolConfig("ovn-empty-lb-events", false)),
		ContainSubstring(boolConfig("enable-admin-network-policy", false)),
		ContainSubstring(boolConfig("allow-icmp-network-policy", false)),
		ContainSubstring(boolConfig("enable-egress-ip", false)),
		ContainSubstring(boolConfig("enable-egress-firewall", false)),
		ContainSubstring(boolConfig("enable-egress-qos", false)),
		ContainSubstring(boolConfig("enable-egress-service", false)),
		ContainSubstring(boolConfig("enable-multi-network", false)),
		ContainSubstring(boolConfig("enable-multi-networkpolicy", false)),
		ContainSubstring(boolConfig("enable-network-segmentation", false)),
		ContainSubstring(boolConfig("enable-route-advertisements", false)),
		ContainSubstring(boolConfig("enable-evpn", false)),
		ContainSubstring(boolConfig("enable-multi-external-gateway", false)),
		ContainSubstring(boolConfig("enable-persistent-ips", false)),
		ContainSubstring(boolConfig("enable-dns-name-resolver", false)),
		ContainSubstring(boolConfig("enable-svc-template-support", false)),
		ContainSubstring(boolConfig("enable-network-qos", false)),
		Not(ContainSubstring("v4-join-subnet=")),
		Not(ContainSubstring("v6-join-subnet=")),
		Not(ContainSubstring("v4-transit-subnet=")),
		Not(ContainSubstring("v6-transit-subnet=")),
		Not(ContainSubstring("transport=")),
		Not(ContainSubstring("[no-overlay]")),
		Not(ContainSubstring("[hybridoverlay]")),
		Not(ContainSubstring("enable-network-connect=")),
		Not(ContainSubstring("enable-preconfigured-udn-addresses=")),
		Not(ContainSubstring("enable-dynamic-udn-allocation=")),
		Not(ContainSubstring("enable-uplink=")),
		Not(ContainSubstring("egressip-node-healthcheck-port=")),
		Not(ContainSubstring("advertised-udn-isolation-mode=")),
		Not(ContainSubstring("udn-deletion-grace-period=")),
		Not(ContainSubstring("enable-lflow-cache=")),
		Not(ContainSubstring("outbound-snat=")),
		Not(ContainSubstring("routing=")),
		Not(ContainSubstring("[bgp-managed]")),
		Not(ContainSubstring("as-number=")),
		Not(ContainSubstring("topology=")),
		Not(ContainSubstring("frr-namespace=")),
		Not(ContainSubstring("frr-namespace=")),
	))

	getResource(ctx, t.ctrlClient, "ovn-k8s-configmap", &rbacv1.Role{})

	roleBinding := getResource(ctx, t.ctrlClient, "ovnkube-node-configmaps", &rbacv1.RoleBinding{})
	Expect(roleBinding.Subjects).To(ContainElement(SatisfyAll(
		HaveField("APIGroup", "rbac.authorization.k8s.io"),
		HaveField("Name", "system:ovn-nodes"),
		HaveField("Kind", "Group"))))

	clusterRoleBinding := getClusterResource(ctx, t.ctrlClient, "ovnkube-node", &rbacv1.ClusterRoleBinding{})
	Expect(clusterRoleBinding.Subjects).To(ContainElement(SatisfyAll(
		HaveField("APIGroup", "rbac.authorization.k8s.io"),
		HaveField("Name", "system:ovn-nodes"),
		HaveField("Kind", "Group"))))

	clusterRole := getClusterResource(ctx, t.ctrlClient, "ovnkube-node", &rbacv1.ClusterRole{})
	Expect(clusterRole.Rules).To(ContainElement(SatisfyAll(
		HaveField("APIGroups", ContainElement("certificates.k8s.io")),
		HaveField("Resources", ContainElement("certificatesigningrequests")))))

	// These are feature-gated
	Expect(clusterRole.Rules).NotTo(ContainElement(SatisfyAll(
		HaveField("APIGroups", ContainElement("network.openshift.io")),
		HaveField("Resources", ContainElement("dnsnameresolvers")))))
	Expect(clusterRole.Rules).NotTo(ContainElement(SatisfyAll(
		HaveField("APIGroups", ContainElement("k8s.ovn.org")),
		HaveField("Resources", ContainElement("routeadvertisements")))))

	// This is feature-gated
	t.assertResourceNotFound(ctx, "default", "", newUnstructured(kind.RouteAdvertisementsGVK))

	// This is for DPU host
	t.assertResourceNotFound(ctx, "ovnkube-node-dpu-leases", resourceNamespace, &rbacv1.RoleBinding{})
}

func (t *TestContext) verifyDefaultOVNKubeIdentityResources(ctx context.Context) {
	daemonSet := t.getDaemonSet(ctx, "ovnkube-identity")
	Expect(daemonSet.Spec.Template.Spec.ImagePullSecrets).To(BeEmpty())
	Expect(daemonSet.Spec.Template.Spec.NodeSelector).NotTo(BeEmpty())
	Expect(daemonSet.Spec.Template.Spec.Affinity).To(BeNil())
	Expect(daemonSet.Spec.Template.Spec.Tolerations).To(Equal([]corev1.Toleration{
		{Operator: corev1.TolerationOpExists},
	}))

	container := getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-identity")
	Expect(container.Image).NotTo(BeEmpty())
	Expect(container.Env).To(SatisfyAll(
		ContainElement(corev1.EnvVar{Name: "K8S_APISERVER", Value: t.ovnK8sOperator.Spec.K8sAPIServer}),
		ContainElement(corev1.EnvVar{Name: "OVNKUBE_LOGLEVEL", Value: "4"}),
		ContainElement(corev1.EnvVar{Name: "OVN_HYBRID_OVERLAY_ENABLE", Value: boolStr(false)}),
		Not(ContainElement(HaveField("Name", "GOTRACEBACK"))),
	))

	admissionWebhookNode := getClusterResource(ctx, t.ctrlClient, "ovn-kubernetes-admission-webhook-node",
		&admissionregv1.ValidatingWebhookConfiguration{})
	Expect(t.ctrlClient.Get(ctx, client.ObjectKey{Name: "ovn-kubernetes-admission-webhook-node"}, admissionWebhookNode)).To(Succeed())
	Expect(admissionWebhookNode.Webhooks).NotTo(BeEmpty())
	Expect(admissionWebhookNode.Webhooks[0].ClientConfig.CABundle).To(BeEmpty())
}

func (t *TestContext) verifyDefaultOVNKubeNodeResources(ctx context.Context) {
	daemonSet := t.getDaemonSet(ctx, "ovnkube-node")
	Expect(daemonSet.Spec.Template.Spec.ImagePullSecrets).To(BeEmpty())
	Expect(daemonSet.Spec.Template.Spec.NodeSelector).NotTo(BeEmpty())
	Expect(daemonSet.Spec.Template.Spec.Affinity.NodeAffinity).NotTo(BeNil())
	Expect(daemonSet.Spec.Template.Spec.Tolerations).To(Equal([]corev1.Toleration{
		{Operator: corev1.TolerationOpExists},
	}))

	nbOvsdb := getContainer(daemonSet.Spec.Template.Spec.Containers, "nb-ovsdb")
	Expect(nbOvsdb.Image).NotTo(BeEmpty())
	Expect(nbOvsdb.Env).To(SatisfyAll(
		ContainElement(corev1.EnvVar{Name: "OVN_GATEWAY_MODE", Value: string(operatorv1alpha1.GatewayModeShared)}),
		ContainElement(corev1.EnvVar{Name: "OVN_ROUTE_ADVERTISEMENTS_ENABLE", Value: boolStr(false)}),
	))

	sbOvsdb := getContainer(daemonSet.Spec.Template.Spec.Containers, "sb-ovsdb")
	Expect(sbOvsdb.Image).NotTo(BeEmpty())

	ovnNorthd := getContainer(daemonSet.Spec.Template.Spec.Containers, "ovn-northd")
	Expect(ovnNorthd.Image).NotTo(BeEmpty())

	ovnkubeController := getContainer(daemonSet.Spec.Template.Spec.Containers, "ovnkube-controller")
	Expect(ovnkubeController.Image).NotTo(BeEmpty())
	Expect(ovnkubeController.Env).To(SatisfyAll(
		ContainElement(corev1.EnvVar{Name: "OVN_NET_CIDR", Value: "10.244.0.0/16/24"}),
		ContainElement(corev1.EnvVar{Name: "OVN_SVC_CIDR", Value: "10.96.0.0/12"}),
		ContainElement(corev1.EnvVar{Name: "OVN_MTU", Value: "1400"}),
		ContainElement(corev1.EnvVar{Name: "OVNKUBE_LOGLEVEL", Value: "4"}),
		ContainElement(corev1.EnvVar{Name: "OVN_MULTICAST_ENABLE", Value: boolStr(false)}),
		ContainElement(corev1.EnvVar{Name: "OVN_EGRESSIP_ENABLE", Value: boolStr(false)}),
		ContainElement(corev1.EnvVar{Name: "OVN_ENABLE_SVC_TEMPLATE_SUPPORT", Value: boolStr(false)}),
		ContainElement(corev1.EnvVar{Name: "OVN_HOST_NETWORK_NAMESPACE", Value: t.ovnK8sOperator.Spec.HostNetworkNamespace}),
		ContainElement(corev1.EnvVar{Name: "OVN_GATEWAY_MODE", Value: string(operatorv1alpha1.GatewayModeShared)}),
		ContainElement(corev1.EnvVar{Name: "OVN_ENABLE_OVNKUBE_IDENTITY", Value: boolStr(true)}),
		Not(ContainElement(HaveField("Name", "GOTRACEBACK"))),
		Not(ContainElement(HaveField("Name", "OVN_EGRESSIP_HEALTHCHECK_PORT"))),
		Not(ContainElement(HaveField("Name", "METRICS_IP"))),
	))

	ovnController := getContainer(daemonSet.Spec.Template.Spec.Containers, "ovn-controller")
	Expect(ovnController.Image).NotTo(BeEmpty())

	ovsMetricsExporter := getContainer(daemonSet.Spec.Template.Spec.Containers, "ovs-metrics-exporter")
	Expect(ovsMetricsExporter.Image).NotTo(BeEmpty())
}

func (t *TestContext) verifyControlPlaneResources(ctx context.Context) {
	deployment := t.getDeployment(ctx, "ovnkube-control-plane")
	Expect(ptr.Deref(deployment.Spec.Replicas, 0)).To(Equal(int32(1)))
	Expect(deployment.Spec.Template.Spec.ImagePullSecrets).To(BeEmpty())
	Expect(deployment.Spec.Template.Spec.NodeSelector).To(BeEmpty())
	Expect(deployment.Spec.Template.Spec.Affinity.NodeAffinity).NotTo(BeNil())
	Expect(deployment.Spec.Template.Spec.Tolerations).To(Equal([]corev1.Toleration{
		{Operator: corev1.TolerationOpExists},
	}))

	Expect(getContainer(deployment.Spec.Template.Spec.Containers, "ovnkube-cluster-manager").Env).To(SatisfyAll(
		ContainElement(corev1.EnvVar{Name: "OVN_NET_CIDR", Value: "10.244.0.0/16/24"}),
		ContainElement(corev1.EnvVar{Name: "OVN_SVC_CIDR", Value: "10.96.0.0/12"}),
		ContainElement(corev1.EnvVar{Name: "OVNKUBE_LOGLEVEL", Value: "4"}),
		ContainElement(corev1.EnvVar{Name: "OVN_MULTICAST_ENABLE", Value: boolStr(false)}),
		ContainElement(corev1.EnvVar{Name: "OVN_EGRESSIP_ENABLE", Value: boolStr(false)}),
		ContainElement(corev1.EnvVar{Name: "OVN_HOST_NETWORK_NAMESPACE", Value: t.ovnK8sOperator.Spec.HostNetworkNamespace}),
		ContainElement(corev1.EnvVar{Name: "OVN_GATEWAY_MODE", Value: string(operatorv1alpha1.GatewayModeShared)}),
		Not(ContainElement(HaveField("Name", "GOTRACEBACK"))),
		Not(ContainElement(HaveField("Name", "OVN_EGRESSIP_HEALTHCHECK_PORT"))),
		Not(ContainElement(HaveField("Name", "METRICS_IP"))),
	))

	clusterRole := getClusterResource(ctx, t.ctrlClient, "ovnkube-cluster-manager", &rbacv1.ClusterRole{})

	// These are feature-gated
	Expect(clusterRole.Rules).NotTo(ContainElement(SatisfyAll(
		HaveField("APIGroups", ContainElement(discovery.GroupName)),
		HaveField("Resources", ContainElement("endpointslices")),
		HaveField("Verbs", ContainElement("create")))))
	Expect(clusterRole.Rules).NotTo(ContainElement(SatisfyAll(
		HaveField("APIGroups", ContainElement("network.openshift.io")),
		HaveField("Resources", ContainElement("dnsnameresolvers")),
		HaveField("Verbs", ContainElement("create")))))
	Expect(clusterRole.Rules).NotTo(ContainElement(SatisfyAll(
		HaveField("APIGroups", ContainElement("k8s.ovn.org")),
		HaveField("Resources", ContainElement("routeadvertisements")))))
	Expect(clusterRole.Rules).NotTo(ContainElement(SatisfyAll(
		HaveField("APIGroups", ContainElement("k8s.ovn.org")),
		HaveField("Resources", ContainElement("clusternetworkconnects")))))

	// These are feature-gated
	t.assertResourceNotFound(ctx, "default-network-annotation", "", &admissionregv1.ValidatingAdmissionPolicy{})
	t.assertResourceNotFound(ctx, "default-network-annotation-binding", "",
		&admissionregv1.ValidatingAdmissionPolicyBinding{})
	t.assertResourceNotFound(ctx, "cnc-annotation-validation", "", &admissionregv1.ValidatingAdmissionPolicy{})
	t.assertResourceNotFound(ctx, "cnc-annotation-validation-binding", "",
		&admissionregv1.ValidatingAdmissionPolicyBinding{})

	validatingAdmissionPolicy := getClusterResource(ctx, t.ctrlClient, "ovn-controller-owned-node-annotations",
		&admissionregv1.ValidatingAdmissionPolicy{})
	clusterManager := "system:serviceaccount:" + resourceNamespace + ":ovnkube-cluster-manager"
	annotationOwners := variableExpression(validatingAdmissionPolicy, "annotationOwners")
	Expect(annotationOwners).To(SatisfyAll(
		MatchRegexp(`"k8s\.ovn\.org/node-subnets":\s*\["`+clusterManager+`"\]`),
		MatchRegexp(`"k8s\.ovn\.org/node-id":\s*\["`+clusterManager+`"\]`),
		MatchRegexp(`"k8s\.ovn\.org/udn-layer2-node-gateway-router-lrp-tunnel-ids":\s*\["`+clusterManager+`"\]`),
		Not(ContainSubstring("k8s.ovn.org/hybrid-overlay-node-subnet")),
	))
}

func (t *TestContext) getDaemonSet(ctx context.Context, name string) *appsv1.DaemonSet {
	return getResource(ctx, t.ctrlClient, name, &appsv1.DaemonSet{})
}

func (t *TestContext) getDeployment(ctx context.Context, name string) *appsv1.Deployment {
	return getResource(ctx, t.ctrlClient, name, &appsv1.Deployment{})
}

func getResource[T client.Object](ctx context.Context, c client.Client, name string, obj T) T {
	Expect(c.Get(ctx, client.ObjectKey{Name: name, Namespace: resourceNamespace}, obj)).To(Succeed())
	return obj
}

func getClusterResource[T client.Object](ctx context.Context, c client.Client, name string, obj T) T {
	Expect(c.Get(ctx, client.ObjectKey{Name: name}, obj)).To(Succeed())
	return obj
}

func variableExpression(policy *admissionregv1.ValidatingAdmissionPolicy, name string) string {
	for _, variable := range policy.Spec.Variables {
		if variable.Name == name {
			return variable.Expression
		}
	}

	Fail("variable " + name + " not found in ValidatingAdmissionPolicy " + policy.Name)
	return ""
}

func getContainer(containers []corev1.Container, name string) *corev1.Container {
	index := slices.IndexFunc(containers, func(c corev1.Container) bool {
		return c.Name == name
	})

	Expect(index).NotTo(Equal(-1), "container "+name+" not found")

	return &containers[index]
}

func boolPtrConfig(name string, v *bool) string {
	return name + "=" + boolPtrValue(v)
}

func boolConfig(name string, v bool) string {
	return boolPtrConfig(name, &v)
}

func boolPtrValue(v *bool) string {
	return boolStr(ptr.Deref(v, false))
}

func boolStr(v bool) string {
	return strconv.FormatBool(v)
}

func newUnstructured(gvk schema.GroupVersionKind) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(gvk)

	return obj
}
