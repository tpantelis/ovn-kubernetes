// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package render_test

import (
	"os"
	"path/filepath"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	sigyaml "sigs.k8s.io/yaml"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/component"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/defaults"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/render"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("TemplateRenderer", func() {
	Describe("RenderAllTemplates", testRenderAllTemplates)
})

func testRenderAllTemplates() {
	t := newTestContext()

	BeforeEach(func() {
		globalDir := filepath.Join(t.tempDir, component.Global)
		Expect(os.MkdirAll(globalDir, 0755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(globalDir, "namespace.yaml"), []byte(NamespaceYAML), 0644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(globalDir, "gates.yaml"), []byte(FeatureGateConfigMapYAML), 0644)).To(Succeed())

		cpDir := filepath.Join(t.tempDir, component.OvnkubeControlPlane)
		Expect(os.MkdirAll(cpDir, 0755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(cpDir, "deployment.yaml"), []byte(ControlPlaneDeploymentYAML), 0644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(cpDir, "rbac.yaml"), []byte(ControlPlaneRBACYAML), 0644)).To(Succeed())

		nodeDir := filepath.Join(t.tempDir, component.OvnkubeNode)
		Expect(os.MkdirAll(nodeDir, 0755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(nodeDir, "daemonset.yaml"), []byte(KubeNodeDaemonsetYAML), 0644)).To(Succeed())

		nodeIdentityDir := filepath.Join(t.tempDir, component.OvnkubeIdentity)
		Expect(os.MkdirAll(nodeIdentityDir, 0755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(nodeIdentityDir, "deployment.yaml"), []byte(NodeIdentityDeploymentYAML), 0644)).To(Succeed())

		Expect(os.WriteFile(filepath.Join(globalDir, "ovnkube-config.yaml"), []byte(OvnkubeConfigConfigMapYAML), 0644)).To(Succeed())
	})

	It("should render global and component templates", func() {
		manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
		Expect(err).ToNot(HaveOccurred())

		// Groups are ordered: global first, then resolved components in
		// embedded-config order.
		Expect(componentNames(manifests)).To(Equal([]string{
			component.Global,
			component.OvnkubeControlPlane,
			component.OvnkubeNode,
		}))

		ns := getRenderedManifestContents(getComponentManifests(manifests, component.Global), "Namespace", &corev1.Namespace{})
		Expect(ns.Name).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))

		cm := getRenderedManifestContents(getComponentManifests(manifests, component.Global), "ConfigMap", &corev1.ConfigMap{})
		Expect(cm.Data).To(SatisfyAll(
			HaveKeyWithValue("egressFirewall", "disabled"),
			HaveKeyWithValue("transitSubnet", BeEmpty()),
			HaveKeyWithValue("egressQoS", "disabled"),
			HaveKeyWithValue("hybridOverlay", "disabled"),
			HaveKeyWithValue("managedRouting", "disabled"),
			HaveKeyWithValue("managedRoutingTopology", ""),
			HaveKeyWithValue("isolationMode", "strict"),
			HaveKeyWithValue("svcTemplateSupport", "false"),
			HaveKeyWithValue("egressIP", "false"),
		))

		// Verify ovnkubeControlPlane components
		cpManifests := getComponentManifests(manifests, component.OvnkubeControlPlane)
		Expect(cpManifests).To(HaveLen(3))

		deployment := getRenderedManifestContents(cpManifests, "Deployment", &appsv1.Deployment{})
		Expect(deployment.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
		Expect(deployment.Name).To(Equal("ovnkube-control-plane"))
		Expect(ptr.Deref(deployment.Spec.Replicas, 0)).To(Equal(int32(2)))
		Expect(deployment.Spec.Template.Spec.Containers).To(HaveLen(1))
		Expect(deployment.Spec.Template.Spec.Containers[0].Name).To(Equal("ovnkube-cluster-manager"))
		Expect(deployment.Spec.Template.Spec.Containers[0].Image).To(Equal("example.io/ovnkube:v1.0@sha256:abc123"))
		Expect(deployment.Spec.Template.Spec.ImagePullSecrets).To(Equal([]corev1.LocalObjectReference{
			{Name: "my-registry-secret"},
		}))
		Expect(deployment.Spec.Template.Annotations[render.ConfigChecksumAnnotation]).To(HaveLen(64))

		sa := getRenderedManifestContents(cpManifests, "ServiceAccount", &corev1.ServiceAccount{})
		Expect(sa.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
		Expect(sa.Name).To(Equal("ovnkube-cluster-manager"))

		clusterRole := getRenderedManifestContents(cpManifests, "ClusterRole", &rbacv1.ClusterRole{})
		Expect(clusterRole.Name).To(Equal("ovnkube-cluster-manager"))
		Expect(clusterRole.Rules).To(BeEmpty())

		// Verify ovnkubeNode components
		nodeManifests := getComponentManifests(manifests, component.OvnkubeNode)
		Expect(nodeManifests).To(HaveLen(1))

		daemonSet := &appsv1.DaemonSet{}
		unmarshalManifest(nodeManifests[0].Content, daemonSet)
		Expect(daemonSet.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
		Expect(daemonSet.Name).To(Equal("ovnkube-node"))
		Expect(daemonSet.Spec.Template.Annotations[render.ConfigChecksumAnnotation]).To(HaveLen(64))
		Expect(daemonSet.Spec.Template.Spec.Tolerations).To(Equal([]corev1.Toleration{
			{Operator: corev1.TolerationOpExists},
		}))
	})

	It("should change the control-plane and node pod templates' checksum annotation when ovnkube-config content changes", func() {
		manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
		Expect(err).ToNot(HaveOccurred())

		cpManifests := getComponentManifests(manifests, component.OvnkubeControlPlane)
		deployment := getRenderedManifestContents(cpManifests, "Deployment", &appsv1.Deployment{})
		checksum := deployment.Spec.Template.Annotations[render.ConfigChecksumAnnotation]
		Expect(checksum).To(HaveLen(64))

		daemonSet := &appsv1.DaemonSet{}
		unmarshalManifest(getComponentManifests(manifests, component.OvnkubeNode)[0].Content, daemonSet)
		Expect(daemonSet.Spec.Template.Annotations[render.ConfigChecksumAnnotation]).To(Equal(checksum))

		t.operatorCR.Spec.MTU = 9000

		manifests, err = t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
		Expect(err).ToNot(HaveOccurred())

		cpManifests = getComponentManifests(manifests, component.OvnkubeControlPlane)
		deployment = getRenderedManifestContents(cpManifests, "Deployment", &appsv1.Deployment{})
		newChecksum := deployment.Spec.Template.Annotations[render.ConfigChecksumAnnotation]
		Expect(newChecksum).To(SatisfyAll(
			HaveLen(64),
			Not(Equal(checksum)),
		))

		daemonSet = &appsv1.DaemonSet{}
		unmarshalManifest(getComponentManifests(manifests, component.OvnkubeNode)[0].Content, daemonSet)
		Expect(daemonSet.Spec.Template.Annotations[render.ConfigChecksumAnnotation]).To(Equal(newChecksum))
	})

	When("the CR overrides a container image", func() {
		BeforeEach(func() {
			t.operatorCR.Spec.Components.OVNKubeControlPlane.ContainerImages = []operatorv1alpha1.ContainerImage{
				{
					Name:       defaults.DefaultImageName,
					Repository: "quay.io/custom/ovn-kube",
					Tag:        "v2.0.0",
				},
			}
		})

		It("should render the image", func() {
			manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			cpManifests := getComponentManifests(manifests, component.OvnkubeControlPlane)
			deployment := getRenderedManifestContents(cpManifests, "Deployment", &appsv1.Deployment{})
			Expect(deployment.Spec.Template.Spec.Containers[0].Image).To(Equal("quay.io/custom/ovn-kube:v2.0.0"))
		})
	})

	When("the CR enables an optional component disabled by default", func() {
		BeforeEach(func() {
			t.operatorCR.Spec.Components.OVNKubeIdentity = &operatorv1alpha1.OptionalComponentSpec{
				Enabled: new(true),
			}
		})

		It("should render associated data", func() {
			manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			identityManifests := getComponentManifests(manifests, component.OvnkubeIdentity)
			deployment := getRenderedManifestContents(identityManifests, "Deployment", &appsv1.Deployment{})
			Expect(deployment.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
			Expect(deployment.Name).To(Equal("ovnkube-identity"))
			Expect(deployment.Spec.Template.Spec.Containers).To(HaveLen(1))
			Expect(deployment.Spec.Template.Spec.Containers[0].Image).To(Equal("example.io/ovnkube:v1.1"))

			cpManifests := getComponentManifests(manifests, component.OvnkubeControlPlane)
			clusterRole := getRenderedManifestContents(cpManifests, "ClusterRole", &rbacv1.ClusterRole{})
			Expect(clusterRole.Rules).To(ConsistOf(rbacv1.PolicyRule{
				APIGroups: []string{"certificates.k8s.io"},
				Resources: []string{"certificatesigningrequests"},
				Verbs:     []string{"get"},
			}))
		})
	})

	When("the CR explicitly disables an optional component already disabled by default", func() {
		BeforeEach(func() {
			t.operatorCR.Spec.Components.OVNKubeIdentity = &operatorv1alpha1.OptionalComponentSpec{
				Enabled: new(false),
			}
		})

		It("should omit it from template data and from the manifests", func() {
			manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			Expect(componentNames(manifests)).ToNot(ContainElement(component.OvnkubeIdentity))

			// The RBAC rule for ovnkubeIdentity should not be present.
			cpManifests := getComponentManifests(manifests, component.OvnkubeControlPlane)
			clusterRole := getRenderedManifestContents(cpManifests, "ClusterRole", &rbacv1.ClusterRole{})
			Expect(clusterRole.Rules).To(BeEmpty())
		})
	})

	When("the CR sets feature gates", func() {
		It("should expose the gate tree to templates as the CR declares it", func() {
			// Some enabled
			t.operatorCR.Spec.FeatureGates = &operatorv1alpha1.FeatureGates{
				Egress: &operatorv1alpha1.EgressSpec{
					Firewall: &operatorv1alpha1.FeatureGateSpec{Enabled: true},
					Qos:      &operatorv1alpha1.FeatureGateSpec{Enabled: true},
				},
			}
			t.operatorCR.Spec.Interconnect = &operatorv1alpha1.InterconnectSpec{
				V4TransitSwitchSubnet: "100.88.0.0/16",
			}

			manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			cm := getRenderedManifestContents(getComponentManifests(manifests, component.Global), "ConfigMap", &corev1.ConfigMap{})
			Expect(cm.Data).To(SatisfyAll(
				HaveKeyWithValue("egressFirewall", "enabled"),
				HaveKeyWithValue("transitSubnet", "100.88.0.0/16"),
				HaveKeyWithValue("egressQoS", "enabled"),
				HaveKeyWithValue("hybridOverlay", "disabled"),
				HaveKeyWithValue("managedRouting", "disabled"),
				HaveKeyWithValue("managedRoutingTopology", ""),
				HaveKeyWithValue("noOverlaySnat", ""),
				HaveKeyWithValue("isolationMode", "strict"),
				HaveKeyWithValue("svcTemplateSupport", "false"),
				HaveKeyWithValue("egressIP", "false"),
			))

			// More enabled
			t.operatorCR.Spec.FeatureGates.HybridOverlay = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
			t.operatorCR.Spec.FeatureGates.UserDefinedNetworks = &operatorv1alpha1.UserDefinedNetworksSpec{
				FeatureGateSpec:         operatorv1alpha1.FeatureGateSpec{Enabled: true},
				AdvertisedIsolationMode: "loose",
			}

			manifests, err = t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			cm = getRenderedManifestContents(getComponentManifests(manifests, component.Global), "ConfigMap", &corev1.ConfigMap{})
			Expect(cm.Data).To(SatisfyAll(
				HaveKeyWithValue("hybridOverlay", "enabled"),
				HaveKeyWithValue("managedRouting", "disabled"),
				HaveKeyWithValue("managedRoutingTopology", ""),
				HaveKeyWithValue("noOverlaySnat", ""),
				HaveKeyWithValue("isolationMode", "loose"),
			))

			// Even more enabled
			t.operatorCR.Spec.FeatureGates.Routing = &operatorv1alpha1.RoutingSpec{
				RouteAdvertisements: &operatorv1alpha1.RouteAdvertisementsSpec{
					FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
				},
			}
			t.operatorCR.Spec.FeatureGates.NoOverlay = &operatorv1alpha1.NoOverlaySpec{
				FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
				Snat:            new(true),
			}

			manifests, err = t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			cm = getRenderedManifestContents(getComponentManifests(manifests, component.Global), "ConfigMap", &corev1.ConfigMap{})
			Expect(cm.Data).To(SatisfyAll(
				HaveKeyWithValue("managedRouting", "disabled"),
				HaveKeyWithValue("managedRoutingTopology", ""),
				HaveKeyWithValue("noOverlaySnat", "true"),
			))

			// Even more enabled
			t.operatorCR.Spec.FeatureGates.NoOverlay.ManagedRouting = &operatorv1alpha1.NoOverlayManagedRoutingSpec{
				FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
				Topology:        "full-mesh",
				ASNumber:        new(uint32(4200000000)),
			}

			manifests, err = t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			cm = getRenderedManifestContents(getComponentManifests(manifests, component.Global), "ConfigMap", &corev1.ConfigMap{})
			Expect(cm.Data).To(SatisfyAll(
				HaveKeyWithValue("managedRouting", "enabled"),
				HaveKeyWithValue("managedRoutingTopology", "full-mesh"),
				HaveKeyWithValue("managedRoutingASNumber", "4200000000"),
				HaveKeyWithValue("noOverlaySnat", "true"),
			))

			// isEnabled renders enabled gates as "true".
			t.operatorCR.Spec.FeatureGates.ServiceTemplateSupport = &operatorv1alpha1.FeatureGateSpec{Enabled: true}
			t.operatorCR.Spec.FeatureGates.Egress.IP = &operatorv1alpha1.EgressIPSpec{
				FeatureGateSpec: operatorv1alpha1.FeatureGateSpec{Enabled: true},
			}

			manifests, err = t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			cm = getRenderedManifestContents(getComponentManifests(manifests, component.Global), "ConfigMap", &corev1.ConfigMap{})
			Expect(cm.Data).To(SatisfyAll(
				HaveKeyWithValue("svcTemplateSupport", "true"),
				HaveKeyWithValue("egressIP", "true"),
			))

			// Explicitly disabled despite being present: Enabled, not presence, must control the gate.
			t.operatorCR.Spec.FeatureGates.ServiceTemplateSupport.Enabled = false
			t.operatorCR.Spec.FeatureGates.Egress.Firewall.Enabled = false

			manifests, err = t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			cm = getRenderedManifestContents(getComponentManifests(manifests, component.Global), "ConfigMap", &corev1.ConfigMap{})
			Expect(cm.Data).To(SatisfyAll(
				HaveKeyWithValue("egressFirewall", "disabled"),
				HaveKeyWithValue("egressQoS", "enabled"),
				HaveKeyWithValue("svcTemplateSupport", "false"),
				HaveKeyWithValue("egressIP", "true"),
			))
		})
	})

	When("the CR overrides a component NodePlacement", func() {
		BeforeEach(func() {
			t.operatorCR.Spec.Components.OVNKubeNode = &operatorv1alpha1.OptionalComponentSpec{
				ComponentSpec: operatorv1alpha1.ComponentSpec{
					NodePlacement: &operatorv1alpha1.NodePlacement{
						NodeSelector: map[string]string{
							"kubernetes.io/arch": "amd64",
						},
						Affinity: &corev1.Affinity{
							NodeAffinity: &corev1.NodeAffinity{
								RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
									NodeSelectorTerms: []corev1.NodeSelectorTerm{
										{
											MatchExpressions: []corev1.NodeSelectorRequirement{
												{
													Key:      "k8s.ovn.org/dpu",
													Operator: corev1.NodeSelectorOpDoesNotExist,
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
					},
				},
			}
		})

		It("should render the node placement fields", func() {
			manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).ToNot(HaveOccurred())

			daemonSet := getRenderedManifestContents(getComponentManifests(manifests, component.OvnkubeNode), "DaemonSet", &appsv1.DaemonSet{})
			Expect(daemonSet.Spec.Template.Spec.NodeSelector).To(Equal(t.operatorCR.Spec.Components.OVNKubeNode.NodePlacement.NodeSelector))
			Expect(daemonSet.Spec.Template.Spec.Affinity).To(Equal(t.operatorCR.Spec.Components.OVNKubeNode.NodePlacement.Affinity))
			Expect(daemonSet.Spec.Template.Spec.Tolerations).To(Equal(t.operatorCR.Spec.Components.OVNKubeNode.NodePlacement.Tolerations))
		})

		When("Tolerations is explicitly set to an empty list", func() {
			BeforeEach(func() {
				t.operatorCR.Spec.Components.OVNKubeNode.NodePlacement.Tolerations = []corev1.Toleration{}
			})

			It("should render no tolerations, not the catch-all default", func() {
				manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
				Expect(err).ToNot(HaveOccurred())

				daemonSet := getRenderedManifestContents(getComponentManifests(manifests, component.OvnkubeNode), "DaemonSet", &appsv1.DaemonSet{})
				Expect(daemonSet.Spec.Template.Spec.Tolerations).To(BeEmpty())
			})
		})
	})

	When("a resolved component has no template directory", func() {
		BeforeEach(func() {
			Expect(os.RemoveAll(filepath.Join(t.tempDir, component.OvnkubeNode))).To(Succeed())
		})

		It("should fail", func() {
			_, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
			Expect(err).To(HaveOccurred())
		})
	})
}

type TestContext struct {
	renderer   *render.TemplateRenderer
	tempDir    string
	config     *defaults.EmbeddedConfig
	operatorCR *operatorv1alpha1.OVNK8sOperator
}

func newTestContext() *TestContext {
	t := &TestContext{}

	BeforeEach(func() {
		var err error
		t.tempDir, err = os.MkdirTemp("", "renderer-test-*")
		Expect(err).ToNot(HaveOccurred())

		DeferCleanup(func() {
			os.RemoveAll(t.tempDir)
		})

		t.config = newEmbeddedConfig()
		t.renderer = render.NewTemplateRenderer(t.tempDir, t.config)

		t.operatorCR = &operatorv1alpha1.OVNK8sOperator{
			ObjectMeta: metav1.ObjectMeta{
				Name: "test-operator"},
			Spec: operatorv1alpha1.OVNK8sOperatorSpec{
				K8sAPIServer:    "https://10.0.0.1:6443",
				PodNetworks:     []operatorv1alpha1.PodNetworkEntry{{CIDR: "10.192.0.0/16", HostPrefix: 26}},
				ServiceNetworks: []string{"10.96.0.0/12"},
				MTU:             1440,
				DeploymentMode:  operatorv1alpha1.DeploymentModeStandard,
				Namespace:       operatorv1alpha1.DefaultWorkloadNamespace,
				ImagePullSecrets: []corev1.LocalObjectReference{
					{Name: "my-registry-secret"},
				},
				Components: &operatorv1alpha1.ComponentsSpec{
					OVNKubeControlPlane: &operatorv1alpha1.ControlPlaneSpec{
						Replicas: new(int32(2)),
					},
				},
			},
		}
	})

	return t
}

func unmarshalManifest(yamlContent string, obj runtime.Object) {
	err := sigyaml.UnmarshalStrict([]byte(yamlContent), obj)
	Expect(err).NotTo(HaveOccurred(), "failed to unmarshal manifest into %T", obj)
}

func getRenderedManifestContents[T runtime.Object](manifests []*render.RenderedManifest, forKindName string, obj T) T {
	for _, manifest := range manifests {
		var kindCheck struct {
			Kind string `json:"kind"`
		}

		Expect(sigyaml.Unmarshal([]byte(manifest.Content), &kindCheck)).To(Succeed())

		if kindCheck.Kind == forKindName {
			unmarshalManifest(manifest.Content, obj)
			return obj
		}
	}

	Fail("Rendered manifest not found for Kind " + forKindName)
	return obj // unreachable, but needed for compiler
}

func getComponentManifests(manifests []*render.ComponentManifest, name string) []*render.RenderedManifest {
	for _, comp := range manifests {
		if comp.Name == name {
			return comp.Manifests
		}
	}
	Fail("Rendered manifests not found for component " + name)
	return nil
}

func componentNames(manifests []*render.ComponentManifest) []string {
	names := make([]string, 0, len(manifests))
	for _, comp := range manifests {
		names = append(names, comp.Name)
	}
	return names
}

var (
	NamespaceYAML = `
apiVersion: v1
kind: Namespace
metadata:
  name: {{ .namespace }}
`

	ControlPlaneDeploymentYAML = `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: ovnkube-control-plane
  namespace: {{ .namespace }}
spec:
  replicas: {{ .components.ovnkubeControlPlane.replicas }}
  template:
    metadata:
      annotations:
        k8s.ovn.org/config-checksum: "{{ .globalConfigChecksum }}"
    spec:
      containers:
      - name: ovnkube-cluster-manager
        image: {{ .components.ovnkubeControlPlane.containers.ovnkubeClusterManager.image }}
      {{- with .imagePullSecrets }}
      imagePullSecrets:
{{ toYaml . | indent 6 }}
      {{- end }}
`

	ControlPlaneRBACYAML = `
apiVersion: v1
kind: ServiceAccount
metadata:
    name: ovnkube-cluster-manager
    namespace: {{ .namespace }}

---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
    name: ovnkube-cluster-manager
rules:
    {{- if hasKey .components "ovnkubeIdentity" }}
    - apiGroups: ["certificates.k8s.io"]
      resources: ["certificatesigningrequests"]
      verbs: ["get"]
    {{- end }}
`

	KubeNodeDaemonsetYAML = `
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: ovnkube-node
  namespace: {{ .namespace }}
spec:
  template:
    metadata:
      annotations:
        k8s.ovn.org/config-checksum: "{{ .globalConfigChecksum }}"
    spec:
      nodeSelector:
      {{- with get .components.ovnkubeNode "nodePlacement" "nodeSelector" }}
{{ toYaml . | indent 8 }}
      {{- end }}
      affinity:
      {{- with get .components.ovnkubeNode "nodePlacement" "affinity" }}
{{ toYaml . | indent 8 }}
      {{- end }}
      tolerations:
      {{- $tolerations := get .components.ovnkubeNode.nodePlacement "tolerations" }}
      {{- if or (not (hasKey .components.ovnkubeNode.nodePlacement "tolerations")) (isNil $tolerations) }}
      - operator: "Exists"
      {{- else if $tolerations }}
{{ toYaml $tolerations | indent 8 }}
      {{- end }}
`
	NodeIdentityDeploymentYAML = `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: ovnkube-identity
  namespace: {{ .namespace }}
spec:
  template:
    spec:
      containers:
      - name: ovnkube-identity
        image: {{ .components.ovnkubeIdentity.containers.ovnkubeIdentity.image }}
`

	FeatureGateConfigMapYAML = `
apiVersion: v1
kind: ConfigMap
metadata:
  name: feature-gates
  namespace: {{ .namespace }}
data:
  egressFirewall: "{{ if get .featureGates.egress.firewall "enabled" }}enabled{{ else }}disabled{{ end }}"
  egressQoS: "{{ if get .featureGates.egress.qos "enabled" }}enabled{{ else }}disabled{{ end }}"
  hybridOverlay: "{{ if get .featureGates.hybridOverlay "enabled" }}enabled{{ else }}disabled{{ end }}"
  managedRouting: "{{ if get .featureGates.noOverlay.managedRouting "enabled" }}enabled{{ else }}disabled{{ end }}"
  managedRoutingTopology: "{{ get .featureGates.noOverlay.managedRouting "topology" }}"
  managedRoutingASNumber: "{{ get .featureGates.noOverlay.managedRouting "asNumber" }}"
  noOverlaySnat: "{{ get .featureGates.noOverlay "snat" }}"
  transitSubnet: "{{ get .interconnect "v4TransitSwitchSubnet" }}"
  svcTemplateSupport: "{{ isEnabled .featureGates.serviceTemplateSupport "enabled" }}"
  egressIP: "{{ isEnabled .featureGates.egress.ip "enabled" }}"
  isolationMode: "{{ or (get .featureGates.userDefinedNetworks "advertisedIsolationMode") "strict" }}"
`

	OvnkubeConfigConfigMapYAML = `
apiVersion: v1
kind: ConfigMap
metadata:
  name: ovnkube-config
  namespace: {{ .namespace }}
data:
  mtu: "{{ .mtu }}"
`
)
