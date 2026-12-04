// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package controller_test

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/controller"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const (
	resourceName      = "test-resource"
	resourceNamespace = "default"
)

// These tests use Ginkgo (BDD-style Go testing framework). Refer to
// http://onsi.github.io/ginkgo/ to learn more about Ginkgo.

func TestControllers(t *testing.T) {
	RegisterFailHandler(Fail)

	RunSpecs(t, "Controller Suite")
}

var _ = BeforeSuite(func() {
	utilruntime.Must(operatorv1alpha1.AddToScheme(scheme.Scheme))
})

type TestContext struct {
	ctrlClient client.Client
	reconciler *controller.OperatorReconciler
}

func newTestContext() *TestContext {
	t := &TestContext{}

	BeforeEach(func() {
		t.ctrlClient = fake.NewClientBuilder().
			WithScheme(scheme.Scheme).
			Build()

		t.reconciler = &controller.OperatorReconciler{
			Client: t.ctrlClient,
			Scheme: scheme.Scheme,
		}
	})

	return t
}

func (t *TestContext) createResource(ctx context.Context, spec *operatorv1alpha1.OVNK8sOperatorSpec) {
	By("Creating the custom resource")

	Expect(t.ctrlClient.Create(ctx, &operatorv1alpha1.OVNK8sOperator{
		ObjectMeta: metav1.ObjectMeta{
			Name:      resourceName,
			Namespace: resourceNamespace,
		},
		Spec: *spec,
	})).To(Succeed())
}

func (t *TestContext) doReconcile(ctx context.Context) (ctrl.Result, error) {
	By("Reconciling the resource")

	return t.reconciler.Reconcile(ctx, reconcile.Request{
		NamespacedName: types.NamespacedName{
			Name:      resourceName,
			Namespace: resourceNamespace,
		},
	})
}

func (t *TestContext) assertReconcileSuccess(ctx context.Context) {
	_, err := t.doReconcile(ctx)
	Expect(err).NotTo(HaveOccurred())
}
