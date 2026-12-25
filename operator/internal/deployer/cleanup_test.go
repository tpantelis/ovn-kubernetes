// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors

package deployer_test

import (
	"context"
	"errors"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/deployer"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func testCleanupResources() {
	t := newTestContext()

	ownedLabels := func() map[string]string {
		return map[string]string{
			deployer.ManagedByLabel: deployer.ManagedBy,
			deployer.OwnerLabel:     t.ovnk8sOperator.Name,
		}
	}

	Context("when operator-owned resources exist", func() {
		BeforeEach(func() {
			nad := newUnstructured(NetworkAttachmentDefinitionGVK, NADefinitionName, Namespace)
			nad.SetLabels(ownedLabels())

			routeAdvertisements := newUnstructured(RouteAdvertisementsGVK, RouteAdvertisementName, "")
			routeAdvertisements.SetLabels(ownedLabels())

			t.clientBuilder = t.clientBuilder.WithObjects(
				&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
					Name: DeploymentName, Namespace: Namespace, Labels: ownedLabels(),
				}},
				&corev1.Service{ObjectMeta: metav1.ObjectMeta{
					Name: ServiceName, Namespace: Namespace, Labels: ownedLabels(),
				}},
				nad,
				routeAdvertisements,
				// Carries no operator labels, so cleanup must not touch it.
				&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
					Name: UnlabelledName, Namespace: Namespace, Labels: map[string]string{"app": "other"},
				}},
				// Carries the operator's labels but lives outside the CR's namespace.
				&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
					Name: ForeignNamespaceName, Namespace: OtherNamespace, Labels: ownedLabels(),
				}},
				// Owned by another operator instance: every instance names its CR
				// the same, so only the owner namespace label tells them apart.
				&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
					Name:      OtherInstanceName,
					Namespace: Namespace,
					Labels: func() map[string]string {
						labels := ownedLabels()
						labels[deployer.OwnerNamespaceLabel] = OtherInstanceNamespace
						return labels
					}(),
				}},
			)
		})

		It("should delete the operator's labelled resources and leave everything else in place", func(ctx context.Context) {
			Expect(t.deployer.CleanupResources(ctx, t.ovnk8sOperator)).To(Succeed())

			t.assertNotFound(ctx, DeploymentName, Namespace, &appsv1.Deployment{})
			t.assertNotFound(ctx, ServiceName, Namespace, &corev1.Service{})
			t.assertNotFound(ctx, NADefinitionName, Namespace, newUnstructured(NetworkAttachmentDefinitionGVK, "", ""))
			t.assertNotFound(ctx, RouteAdvertisementName, "", newUnstructured(RouteAdvertisementsGVK, "", ""))

			Expect(t.client.Get(ctx, client.ObjectKey{Name: UnlabelledName, Namespace: Namespace}, &appsv1.Deployment{})).To(Succeed(),
				"expected the unlabelled deployment to survive")
			Expect(t.client.Get(ctx, client.ObjectKey{Name: ForeignNamespaceName, Namespace: OtherNamespace}, &appsv1.Deployment{})).To(Succeed(),
				"expected the deployment outside the CR namespace to survive")
			Expect(t.client.Get(ctx, client.ObjectKey{Name: OtherInstanceName, Namespace: Namespace}, &appsv1.Deployment{})).To(Succeed(),
				"expected the deployment owned by another operator instance to survive")
		})
	})

	It("should succeed when no resources exist", func(ctx context.Context) {
		Expect(t.deployer.CleanupResources(ctx, t.ovnk8sOperator)).To(Succeed())
	})

	When("deleting a resource fails", func() {
		BeforeEach(func() {
			t.clientBuilder = t.clientBuilder.WithObjects(
				&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
					Name: DeploymentName, Namespace: Namespace, Labels: ownedLabels(),
				}},
				&corev1.Service{ObjectMeta: metav1.ObjectMeta{
					Name: ServiceName, Namespace: Namespace, Labels: ownedLabels(),
				}},
			).WithInterceptorFuncs(interceptor.Funcs{
				// Deployments are processed before services in the reverse resource order, so failing this
				// delete proves cleanup continues with the remaining resources.
				Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
					if obj.GetName() == DeploymentName {
						return errors.New("simulated delete failure")
					}

					return c.Delete(ctx, obj, opts...)
				},
			})
		})

		It("should delete the remaining resources and report the failure", func(ctx context.Context) {
			err := t.deployer.CleanupResources(ctx, t.ovnk8sOperator)
			Expect(err).To(MatchError(ContainSubstring("cleanup completed with 1 error")))

			// The service is processed after the deployment and was still deleted despite the deployment's failed delete.
			t.assertNotFound(ctx, ServiceName, Namespace, &corev1.Service{})

			Expect(t.client.Get(ctx, client.ObjectKey{Name: DeploymentName, Namespace: Namespace}, &appsv1.Deployment{})).To(Succeed(),
				"expected the deployment whose delete failed to remain")
		})
	})

	When("listing a resource type fails", func() {
		BeforeEach(func() {
			t.clientBuilder = t.clientBuilder.WithObjects(
				&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
					Name: DeploymentName, Namespace: Namespace, Labels: ownedLabels(),
				}},
				&corev1.Service{ObjectMeta: metav1.ObjectMeta{
					Name: ServiceName, Namespace: Namespace, Labels: ownedLabels(),
				}},
			).WithInterceptorFuncs(interceptor.Funcs{
				// Deployments are processed before services in the reverse resource order, so failing this
				// list proves cleanup continues with the remaining resources.
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if list.GetObjectKind().GroupVersionKind().Kind == "DeploymentList" {
						return errors.New("simulated list failure")
					}

					return c.List(ctx, list, opts...)
				},
			})
		})

		It("should delete the remaining resources and report the failure", func(ctx context.Context) {
			err := t.deployer.CleanupResources(ctx, t.ovnk8sOperator)
			Expect(err).To(MatchError(ContainSubstring("cleanup completed with 1 error")))

			// The service is processed after the deployment and was still deleted despite the failed deployment list.
			t.assertNotFound(ctx, ServiceName, Namespace, &corev1.Service{})

			Expect(t.client.Get(ctx, client.ObjectKey{Name: DeploymentName, Namespace: Namespace}, &appsv1.Deployment{})).To(Succeed(),
				"expected the deployment whose list failed to remain")
		})
	})
}
