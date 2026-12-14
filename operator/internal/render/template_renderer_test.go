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
	})

	It("should render global and component templates", func() {
		manifests, err := t.renderer.RenderAllTemplates(t.operatorCR, render.RenderOptions{})
		Expect(err).ToNot(HaveOccurred())

		// Verify global components
		Expect(manifests).To(HaveKey(component.Global))
		Expect(manifests[component.Global]).To(HaveLen(1))

		ns := &corev1.Namespace{}
		unmarshalManifest(manifests[component.Global][0].Content, ns)
		Expect(ns.Name).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))

		// Verify ovnkubeControlPlane components
		Expect(manifests).To(HaveKey(component.OvnkubeControlPlane))
		Expect(manifests[component.OvnkubeControlPlane]).To(HaveLen(3))

		deployment := getRenderedManifestContents(manifests[component.OvnkubeControlPlane], "Deployment", &appsv1.Deployment{})
		Expect(deployment.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
		Expect(deployment.Name).To(Equal("ovnkube-control-plane"))
		Expect(ptr.Deref(deployment.Spec.Replicas, 0)).To(Equal(int32(2)))
		Expect(deployment.Spec.Template.Spec.Containers).To(HaveLen(1))
		Expect(deployment.Spec.Template.Spec.Containers[0].Name).To(Equal("ovnkube-cluster-manager"))
		Expect(deployment.Spec.Template.Spec.Containers[0].Image).To(Equal("example.io/ovnkube:v1.0@sha256:abc123"))
		Expect(deployment.Spec.Template.Spec.ImagePullSecrets).To(Equal([]corev1.LocalObjectReference{
			{Name: "my-registry-secret"},
		}))

		sa := getRenderedManifestContents(manifests[component.OvnkubeControlPlane], "ServiceAccount", &corev1.ServiceAccount{})
		Expect(sa.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
		Expect(sa.Name).To(Equal("ovnkube-cluster-manager"))

		clusterRole := getRenderedManifestContents(manifests[component.OvnkubeControlPlane], "ClusterRole", &rbacv1.ClusterRole{})
		Expect(clusterRole.Name).To(Equal("ovnkube-cluster-manager"))
		Expect(clusterRole.Rules).To(BeEmpty())

		// Verify ovnkubeNode components
		Expect(manifests).To(HaveKey(component.OvnkubeNode))
		Expect(manifests[component.OvnkubeNode]).To(HaveLen(1))

		daemonSet := &appsv1.DaemonSet{}
		unmarshalManifest(manifests[component.OvnkubeNode][0].Content, daemonSet)
		Expect(daemonSet.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
		Expect(daemonSet.Name).To(Equal("ovnkube-node"))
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

			deployment := getRenderedManifestContents(manifests[component.OvnkubeControlPlane], "Deployment", &appsv1.Deployment{})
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

			deployment := getRenderedManifestContents(manifests[component.OvnkubeIdentity], "Deployment", &appsv1.Deployment{})
			Expect(deployment.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
			Expect(deployment.Name).To(Equal("ovnkube-identity"))
			Expect(deployment.Spec.Template.Spec.Containers).To(HaveLen(1))
			Expect(deployment.Spec.Template.Spec.Containers[0].Image).To(Equal("example.io/ovnkube:v1.1"))

			clusterRole := getRenderedManifestContents(manifests[component.OvnkubeControlPlane], "ClusterRole", &rbacv1.ClusterRole{})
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

			Expect(manifests).ToNot(HaveKey(component.OvnkubeIdentity))

			// The RBAC rule for ovnkubeIdentity should not be present.
			clusterRole := getRenderedManifestContents(manifests[component.OvnkubeControlPlane], "ClusterRole", &rbacv1.ClusterRole{})
			Expect(clusterRole.Rules).To(BeEmpty())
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

			daemonSet := getRenderedManifestContents(manifests[component.OvnkubeNode], "DaemonSet", &appsv1.DaemonSet{})
			Expect(daemonSet.Spec.Template.Spec.NodeSelector).To(Equal(t.operatorCR.Spec.Components.OVNKubeNode.NodePlacement.NodeSelector))
			Expect(daemonSet.Spec.Template.Spec.Affinity).To(Equal(t.operatorCR.Spec.Components.OVNKubeNode.NodePlacement.Affinity))
			Expect(daemonSet.Spec.Template.Spec.Tolerations).To(Equal(t.operatorCR.Spec.Components.OVNKubeNode.NodePlacement.Tolerations))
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
      {{- with get .components.ovnkubeNode "nodePlacement" "tolerations" }}
{{ toYaml . | indent 8 }}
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
)
