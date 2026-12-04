// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package controller_test

import (
	"context"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"

	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Operator Controller", func() {
	Context("Reconciliation", testReconciliation)
})

func testReconciliation() {
	t := newTestContext()

	It("should successfully reconcile the resource", func(ctx context.Context) {
		t.createResource(ctx, &operatorv1alpha1.OVNK8sOperatorSpec{})
		t.assertReconcileSuccess(ctx)

		// TODO(user): Add assertions for expected reconciliation behavior.
		// For example, verify that the reconciler created expected resources:
		//
		// deploy := &appsv1.Deployment{}
		// err = fakeClient.Get(ctx, types.NamespacedName{
		//     Name: "ovnkube-control-plane", Namespace: resourceNamespace,
		// }, deploy)
		// Expect(err).NotTo(HaveOccurred())
	})
}
