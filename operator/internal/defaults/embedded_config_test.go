// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package defaults_test

import (
	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/component"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/defaults"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("EmbeddedConfig", func() {
	Describe("ResolveComponents", testResolveComponents)
})

func testResolveComponents() {
	var (
		config     *defaults.EmbeddedConfig
		operatorCR *operatorv1alpha1.OVNK8sOperator
	)

	BeforeEach(func() {
		var err error
		config, err = defaults.LoadEmbeddedConfig()
		Expect(err).ToNot(HaveOccurred())

		operatorCR = &operatorv1alpha1.OVNK8sOperator{
			Spec: operatorv1alpha1.OVNK8sOperatorSpec{
				DeploymentMode: operatorv1alpha1.DeploymentModeStandard,
			},
		}
	})

	It("should resolve default components for standard mode with no overrides", func() {
		resolved, err := config.ResolveComponents(operatorCR)
		Expect(err).ToNot(HaveOccurred())
		Expect(resolved).To(ConsistOf(
			HaveField("ResourceName", component.OvnkubeControlPlane),
			HaveField("ResourceName", component.OvnkubeIdentity),
			HaveField("ResourceName", component.OvnkubeNode)))
	})

	It("should fail for unknown deployment mode", func() {
		operatorCR.Spec.DeploymentMode = "nonexistent"

		_, err := config.ResolveComponents(operatorCR)
		Expect(err).To(HaveOccurred())
	})

	When("the CR overrides optional component enabled state", func() {
		It("should resolve the components based on the explicit enablement", func() {
			operatorCR.Spec.Components = &operatorv1alpha1.ComponentsSpec{
				OVNKubeIdentity: &operatorv1alpha1.OptionalComponentSpec{
					Enabled: new(false),
				},
				OVNKubeNodeDPUHost: &operatorv1alpha1.OptionalComponentSpec{
					Enabled: new(true),
				},
			}

			resolved, err := config.ResolveComponents(operatorCR)
			Expect(err).ToNot(HaveOccurred())
			Expect(resolved).To(ConsistOf(
				HaveField("ResourceName", component.OvnkubeControlPlane),
				HaveField("ResourceName", component.OvnkubeNode),
				HaveField("ResourceName", component.OvnkubeNodeDpuHost)))
		})
	})
}
