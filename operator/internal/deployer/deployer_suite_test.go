// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package deployer_test

import (
	"context"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	operatoralpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/deployer"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/kind"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/render"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const (
	ComponentName          = "test-component"
	DeploymentName         = "test-deployment"
	DaemonsetName          = "test-daemonset"
	Namespace              = "test-namespace"
	NADefinitionName       = "ovn-primary"
	ConfigMapName          = "test-config"
	RouteAdvertisementName = "advertise-default-network"
	ServiceName            = "test-service"
	UnlabelledName         = "unlabelled-deployment"
	ForeignNamespaceName   = "foreign-namespace-deployment"
	OtherNamespace         = "other-namespace"
	OperatorNamespace      = "operator-namespace"
	OtherInstanceName      = "other-instance-deployment"
	OtherInstanceNamespace = "other-instance-namespace"
)

var (
	NetworkAttachmentDefinitionGVK = schema.GroupVersionKind{Group: "k8s.cni.cncf.io", Version: "v1", Kind: kind.NetworkAttachmentDefinition}
	RouteAdvertisementsGVK         = schema.GroupVersionKind{Group: "k8s.ovn.org", Version: "v1", Kind: kind.RouteAdvertisements}
)

func TestDeployer(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Deployer Suite")
}

type TestContext struct {
	deployer       deployer.Interface
	client         client.Client
	clientBuilder  *fake.ClientBuilder
	scheme         *runtime.Scheme
	ovnk8sOperator *operatoralpha1.OVNK8sOperator
}

func newTestContext() *TestContext {
	t := &TestContext{}

	BeforeEach(func() {
		t.scheme = runtime.NewScheme()
		Expect(operatoralpha1.AddToScheme(t.scheme)).To(Succeed())
		Expect(appsv1.AddToScheme(t.scheme)).To(Succeed())
		Expect(corev1.AddToScheme(t.scheme)).To(Succeed())

		t.clientBuilder = fake.NewClientBuilder().WithScheme(t.scheme)

		t.ovnk8sOperator = &operatoralpha1.OVNK8sOperator{
			ObjectMeta: metav1.ObjectMeta{
				Name:      operatoralpha1.SingletonName,
				Namespace: OperatorNamespace,
			},
			Spec: operatoralpha1.OVNK8sOperatorSpec{
				Namespace: Namespace,
			},
		}
	})

	JustBeforeEach(func() {
		t.client = t.clientBuilder.Build()
		t.deployer = deployer.New(t.client, t.scheme)
	})

	return t
}

func (t *TestContext) assertLabels(labels map[string]string) {
	Expect(labels).To(And(
		HaveKeyWithValue(deployer.ComponentLabel, ComponentName),
		HaveKeyWithValue(deployer.ManagedByLabel, deployer.ManagedBy),
		HaveKeyWithValue(deployer.OwnerLabel, t.ovnk8sOperator.Name),
		HaveKeyWithValue(deployer.OwnerNamespaceLabel, t.ovnk8sOperator.Namespace),
	))
}

func (t *TestContext) deployContent(ctx context.Context, content string) {
	_, err := t.deployer.DeployComponentManifests(ctx, ComponentName, []*render.RenderedManifest{{Content: content}}, t.ovnk8sOperator)
	Expect(err).ToNot(HaveOccurred())
}

func (t *TestContext) assertNotFound(ctx context.Context, name, ns string, obj client.Object) {
	err := t.client.Get(ctx, client.ObjectKey{Name: name, Namespace: ns}, obj)
	Expect(apierrors.IsNotFound(err)).To(BeTrue())
}

func renderedManifest(content string, name string) *render.RenderedManifest {
	return &render.RenderedManifest{Content: strings.NewReplacer("$NAME$", name, "$NAMESPACE$", Namespace).Replace(content)}
}

func newUnstructured(gvk schema.GroupVersionKind, name string, ns string) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(gvk)
	obj.SetName(name)
	obj.SetNamespace(ns)

	return obj
}
