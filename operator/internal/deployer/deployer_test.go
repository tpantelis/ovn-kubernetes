// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package deployer_test

import (
	"context"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/deployer"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/kind"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/render"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Deployer", func() {
	Describe("DeployComponentManifests", testDeployComponentManifests)
	Describe("CleanupResources", testCleanupResources)
})

func testDeployComponentManifests() {
	t := newTestContext()

	It("should return empty workload resources with empty manifests", func(ctx context.Context) {
		workloads, err := t.deployer.DeployComponentManifests(ctx, ComponentName, []*render.RenderedManifest{}, t.ovnk8sOperator)

		Expect(err).ToNot(HaveOccurred())
		Expect(workloads).To(BeEmpty())
	})

	It("should deploy workloads, non-workloads, and custom/cluster-scoped kinds, returning only the workloads", func(ctx context.Context) {
		manifests := []*render.RenderedManifest{
			renderedManifest(ConfigMapManifestYAML, ConfigMapName),
			renderedManifest(DeploymentManifestYAML, DeploymentName),
			renderedManifest(DaemonSetManifestYAML, DaemonsetName),
			renderedManifest(NadManifestYAML, NADefinitionName),
			renderedManifest(RouteAdvertisementsManifestYAML, RouteAdvertisementName),
		}

		workloads, err := t.deployer.DeployComponentManifests(ctx, ComponentName, manifests, t.ovnk8sOperator)
		Expect(err).ToNot(HaveOccurred())

		Expect(workloads).To(ConsistOf(SatisfyAll(
			HaveField("Object", Satisfy(func(o client.Object) bool {
				return o != nil && o.GetName() == DeploymentName && o.GetObjectKind().GroupVersionKind().Kind == kind.Deployment
			})),
			HaveField("Type", kind.Deployment),
			HaveField("Name", DeploymentName),
		), SatisfyAll(
			HaveField("Object", Satisfy(func(o client.Object) bool {
				return o != nil && o.GetName() == DaemonsetName && o.GetObjectKind().GroupVersionKind().Kind == kind.DaemonSet
			})),
			HaveField("Type", kind.DaemonSet),
			HaveField("Name", DaemonsetName),
		)))

		deployment := &appsv1.Deployment{}
		Expect(t.client.Get(ctx, client.ObjectKey{Name: DeploymentName, Namespace: Namespace}, deployment)).To(Succeed())
		Expect(deployment.Spec.Template.Spec.Containers).To(HaveLen(1))
		Expect(deployment.Spec.Template.Spec.Containers[0].Name).To(Equal("nginx-container"))
		t.assertLabels(deployment.Labels)

		daemonSet := &appsv1.DaemonSet{}
		Expect(t.client.Get(ctx, client.ObjectKey{Name: DaemonsetName, Namespace: Namespace}, daemonSet)).To(Succeed())
		Expect(daemonSet.Spec.Template.Spec.Containers).To(HaveLen(1))
		Expect(daemonSet.Spec.Template.Spec.Containers[0].Name).To(Equal("ds-container"))
		t.assertLabels(daemonSet.Labels)

		configMap := &corev1.ConfigMap{}
		Expect(t.client.Get(ctx, client.ObjectKey{Name: ConfigMapName, Namespace: Namespace}, configMap)).To(Succeed())
		Expect(configMap.Data).To(HaveKeyWithValue("foo", "bar"))
		Expect(configMap.Labels).To(HaveKeyWithValue("existing-label", "existing-value"))
		t.assertLabels(configMap.Labels)

		nad := &unstructured.Unstructured{}
		nad.SetGroupVersionKind(schema.GroupVersionKind{Group: "k8s.cni.cncf.io", Version: "v1", Kind: kind.NetworkAttachmentDefinition})
		Expect(t.client.Get(ctx, client.ObjectKey{Name: NADefinitionName, Namespace: Namespace}, nad)).To(Succeed())
		t.assertLabels(nad.GetLabels())

		routeAdvertisements := &unstructured.Unstructured{}
		routeAdvertisements.SetGroupVersionKind(schema.GroupVersionKind{Group: "k8s.ovn.org", Version: "v1", Kind: kind.RouteAdvertisements})
		Expect(t.client.Get(ctx, client.ObjectKey{Name: RouteAdvertisementName}, routeAdvertisements)).To(Succeed())
		t.assertLabels(routeAdvertisements.GetLabels())
	})

	It("should update existing resources when deploying again", func(ctx context.Context) {
		key := client.ObjectKey{Name: ConfigMapName, Namespace: Namespace}
		configMapManifest := renderedManifest(ConfigMapManifestYAML, ConfigMapName)

		t.deployContent(ctx, configMapManifest.Content)

		configMap := &corev1.ConfigMap{}
		Expect(t.client.Get(ctx, key, configMap)).To(Succeed())
		Expect(configMap.Data).To(HaveKeyWithValue("foo", "bar"))

		updatedContent := strings.Replace(configMapManifest.Content, "foo: bar", "foo: bar2", 1)
		t.deployContent(ctx, updatedContent)

		configMap = &corev1.ConfigMap{}
		Expect(t.client.Get(ctx, key, configMap)).To(Succeed())
		Expect(configMap.Data).To(HaveKeyWithValue("foo", "bar2"))
	})

	Context("", func() {
		BeforeEach(func() {
			t.clientBuilder = t.clientBuilder.WithReturnManagedFields()
		})

		It("should own the fields it applies and remove fields it no longer renders", func(ctx context.Context) {
			key := client.ObjectKey{Name: ConfigMapName, Namespace: Namespace}
			configMapManifest := renderedManifest(ConfigMapManifestYAML, ConfigMapName)

			// The first deploy applies both data keys, so the operator's field manager owns them.
			t.deployContent(ctx, configMapManifest.Content+"\n  extra: value")

			// Another actor edits one of the fields, taking ownership of it.
			configMap := &corev1.ConfigMap{}
			Expect(t.client.Get(ctx, key, configMap)).To(Succeed())
			configMap.Data["foo"] = "edited"
			Expect(t.client.Update(ctx, configMap, client.FieldOwner("someone-else"))).To(Succeed())

			// Re-deploying without the extra key removes it, and force ownership restores the edited field to what is rendered.
			t.deployContent(ctx, configMapManifest.Content)

			configMap = &corev1.ConfigMap{}
			Expect(t.client.Get(ctx, key, configMap)).To(Succeed())
			Expect(configMap.Data).To(Equal(map[string]string{"foo": "bar"}))
			Expect(configMap.ManagedFields).To(ContainElement(SatisfyAll(
				HaveField("Manager", deployer.FieldManager),
				HaveField("Operation", metav1.ManagedFieldsOperationApply),
			)))
		})
	})

	It("should fail when a manifest cannot be classified", func(ctx context.Context) {
		for _, content := range []string{
			"invalid: yaml: content: [unclosed",
			"apiVersion: v1\nmetadata:\n  name: test-config", // no kind field
		} {
			workloads, err := t.deployer.DeployComponentManifests(ctx, ComponentName, []*render.RenderedManifest{
				renderedManifest(DeploymentManifestYAML, DeploymentName),
				renderedManifest(content, ""),
			}, t.ovnk8sOperator)

			Expect(err).To(MatchError(ContainSubstring("failed to classify manifests")))
			Expect(workloads).To(BeEmpty())
		}
	})
}

const (
	DeploymentManifestYAML = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: $NAME$
  namespace: $NAMESPACE$
spec:
  replicas: 1
  selector:
    matchLabels:
      app: test
  template:
    metadata:
      labels:
        app: test
    spec:
      containers:
      - name: nginx-container
        image: nginx`

	DaemonSetManifestYAML = `apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: $NAME$
  namespace: $NAMESPACE$
spec:
  selector:
    matchLabels:
      app: test-ds
  template:
    metadata:
      labels:
        app: test-ds
    spec:
      containers:
      - name: ds-container
        image: ds-image`

	ConfigMapManifestYAML = `apiVersion: v1
kind: ConfigMap
metadata:
  name: $NAME$
  namespace: $NAMESPACE$
  labels:
    existing-label: existing-value
data:
  foo: bar`

	NadManifestYAML = `apiVersion: k8s.cni.cncf.io/v1
kind: NetworkAttachmentDefinition
metadata:
  name: $NAME$
  namespace: $NAMESPACE$
spec:
  config: '{"cniVersion":"0.4.0","name":"ovn-primary","type":"ovn-k8s-cni-overlay"}'`

	RouteAdvertisementsManifestYAML = `apiVersion: k8s.ovn.org/v1
kind: RouteAdvertisements
metadata:
  name: $NAME$
spec:
  networkSelectors:
  - networkSelectionType: DefaultNetwork
  nodeSelector: {}
  advertisements:
  - PodNetwork`
)
