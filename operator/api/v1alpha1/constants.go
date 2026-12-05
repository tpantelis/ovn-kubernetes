// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

const (
	// OperatorNamespace is the only namespace where the OVNK8sOperator CR is
	// reconciled. The manager's cache is restricted to this namespace, and the
	// operator's RBAC grants access to ovnk8soperators only here.
	OperatorNamespace = "ovnk8s-operator-system"

	// SingletonName is the required metadata.name of the OVNK8sOperator CR.
	// The reconciler ignores CRs with any other name.
	SingletonName = "default"

	DefaultWorkloadNamespace = "ovn-kubernetes"
)
