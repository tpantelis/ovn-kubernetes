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
		Expect(*deployment.Spec.Replicas).To(Equal(int32(3)))
		Expect(deployment.Spec.Template.Spec.ImagePullSecrets).To(Equal([]corev1.LocalObjectReference{
			{Name: "my-registry-secret"},
		}))

		sa := getRenderedManifestContents(manifests[component.OvnkubeControlPlane], "ServiceAccount", &corev1.ServiceAccount{})
		Expect(sa.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
		Expect(sa.Name).To(Equal("ovnkube-cluster-manager"))

		clusterRole := getRenderedManifestContents(manifests[component.OvnkubeControlPlane], "ClusterRole", &rbacv1.ClusterRole{})
		Expect(clusterRole.Name).To(Equal("ovnkube-cluster-manager"))

		// Verify ovnkubeNode components
		Expect(manifests).To(HaveKey(component.OvnkubeNode))
		Expect(manifests[component.OvnkubeNode]).To(HaveLen(1))

		daemonSet := &appsv1.DaemonSet{}
		unmarshalManifest(manifests[component.OvnkubeNode][0].Content, daemonSet)
		Expect(daemonSet.Namespace).To(Equal(operatorv1alpha1.DefaultWorkloadNamespace))
		Expect(daemonSet.Name).To(Equal("ovnkube-node"))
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
  name: {{ .global.namespace }}
`

	ControlPlaneDeploymentYAML = `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: ovnkube-control-plane
  namespace: {{ .global.namespace }}
spec:
  replicas: {{or .ovnkubeControlPlane.replicas 3}}
  template:
    spec:
      {{- with .global.imagePullSecrets }}
      imagePullSecrets:
{{ toYaml . | indent 6 }}
      {{- end }}
`

	ControlPlaneRBACYAML = `
apiVersion: v1
kind: ServiceAccount
metadata:
    name: ovnkube-cluster-manager
    namespace: {{ .global.namespace }}

---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
    name: ovnkube-cluster-manager
rules:
`

	KubeNodeDaemonsetYAML = `
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: ovnkube-node
  namespace: {{ .global.namespace }}
`
)
