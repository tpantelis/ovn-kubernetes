// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package defaults

import (
	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/component"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("parseAndValidateConfig", func() {
	Specify("a valid configuration should parse and validate successfully", func() {
		config, err := parseAndValidateConfig([]byte(ValidConfigYAML))
		Expect(err).ToNot(HaveOccurred())
		Expect(config.Version).To(Equal("1.2.0"))
		Expect(config.MinUpgradeVersion).To(Equal("1.0.0"))

		Expect(config.Modes).To(HaveKey(operatorv1alpha1.DeploymentModeStandard))
		Expect(config.Modes[operatorv1alpha1.DeploymentModeStandard].Components).To(ConsistOf(
			component.OvnkubeControlPlane, component.OvnkubeNode))
		Expect(config.Modes[operatorv1alpha1.DeploymentModeStandard].OptionalComponents).To(ConsistOf(
			OptionalComponent{Name: component.OvnkubeIdentity, EnabledByDefault: true}))

		cpComp := config.GetComponent(component.OvnkubeControlPlane)
		Expect(cpComp).NotTo(BeNil())
		Expect(cpComp.ResourceType).To(Equal("Deployment"))
		Expect(cpComp.ContainerImages).To(ConsistOf(EmbeddedContainerImage{
			Name:       DefaultImageName,
			Repository: "ghcr.io/ovn-org/ovn-kubernetes",
			Tag:        "master",
		}))
		Expect(cpComp.ContainerImageMapping).To(HaveKeyWithValue(DefaultImageName, []string{"ovnkube-controller"}))

		kubeNodeComp := config.GetComponent(component.OvnkubeNode)
		Expect(kubeNodeComp).NotTo(BeNil())
		Expect(kubeNodeComp.ResourceType).To(Equal("DaemonSet"))

		identityComp := config.GetComponent(component.OvnkubeIdentity)
		Expect(identityComp).NotTo(BeNil())
		Expect(identityComp.ResourceType).To(Equal("DaemonSet"))
		Expect(identityComp.DependsOn).To(Equal([]string{component.OvnkubeControlPlane}))
	})

	When("when image linker vars are set", func() {
		BeforeEach(func() {
			originalRepo := OvnKubeImageRepository
			originalTag := OvnKubeImageTag
			originalDigest := OvnKubeImageDigest

			OvnKubeImageRepository = "quay.io/acme/ovn-kube"
			OvnKubeImageTag = "v1.2.3"
			OvnKubeImageDigest = "abc123"

			DeferCleanup(func() {
				OvnKubeImageRepository = originalRepo
				OvnKubeImageTag = originalTag
				OvnKubeImageDigest = originalDigest
			})
		})

		It("should override default image info", func() {
			config, err := parseAndValidateConfig([]byte(ValidConfigYAML))
			Expect(err).ToNot(HaveOccurred())

			cpComp := config.GetComponent(component.OvnkubeControlPlane)
			Expect(cpComp.ContainerImages).To(ConsistOf(EmbeddedContainerImage{
				Name:       DefaultImageName,
				Repository: OvnKubeImageRepository,
				Tag:        OvnKubeImageTag,
				SHA256:     OvnKubeImageDigest,
			}))
		})

		It("should strip the sha256: prefix from digest", func() {
			OvnKubeImageDigest = "sha256:abc123def456"

			config, err := parseAndValidateConfig([]byte(ValidConfigYAML))
			Expect(err).ToNot(HaveOccurred())

			cpComp := config.GetComponent(component.OvnkubeControlPlane)
			Expect(cpComp.ContainerImages).To(ContainElement(HaveField("SHA256", "abc123def456")))
		})

		It("should add default image if missing in the component but referenced in mapping", func() {
			config, err := parseAndValidateConfig([]byte(MissingImageYAML))
			Expect(err).ToNot(HaveOccurred())

			comp := config.GetComponent(component.OvnkubeControlPlane)
			Expect(comp.ContainerImages).To(ConsistOf(EmbeddedContainerImage{
				Name:       DefaultImageName,
				Repository: OvnKubeImageRepository,
				Tag:        OvnKubeImageTag,
				SHA256:     OvnKubeImageDigest,
			}))
		})
	})

	Context("version validation", func() {
		It("should fail when the version is empty", func() {
			_, err := parseAndValidateConfig([]byte(`version: ""`))
			Expect(err).To(HaveOccurred())
		})

		It("should fail when the version is not a valid semver", func() {
			_, err := parseAndValidateConfig([]byte(`version: "not-a-version"`))
			Expect(err).To(HaveOccurred())
		})
	})

	Context("minUpgradeVersion validation", func() {
		It("should fail when minUpgradeVersion is not a valid semver", func() {
			_, err := parseAndValidateConfig([]byte(`version: "1.2.0"
minUpgradeVersion: "invalid"`))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not a valid semantic version"))
		})

		It("should fail when minUpgradeVersion equals version", func() {
			_, err := parseAndValidateConfig([]byte(`version: "1.2.0"
minUpgradeVersion: "1.2.0"`))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("must be lower than version"))
		})

		It("should fail when minUpgradeVersion is higher than version", func() {
			_, err := parseAndValidateConfig([]byte(`version: "1.2.0"
minUpgradeVersion: "1.3.0"`))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("must be lower than version"))
		})
	})

	Context("component validation", func() {
		It("should fail when a component has no resourceName", func() {
			_, err := parseAndValidateConfig([]byte(NoResourceNameYAML))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("empty resourceName"))
		})

		It("should fail when a containerImageMapping references non-existent image", func() {
			_, err := parseAndValidateConfig([]byte(NonExistentImageYAML))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("no containerImage"))
		})

		It("should fail when a component resourceName is declared more than once", func() {
			_, err := parseAndValidateConfig([]byte(DuplicateComponentNameYAML))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("declared more than once"))
			Expect(err.Error()).To(ContainSubstring("ovnkubeNode"))
		})

		It("should fail when a component dependsOn references undeclared component", func() {
			_, err := parseAndValidateConfig([]byte(UndeclaredDependencyYAML))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("dependsOn references undeclared component"))
			Expect(err.Error()).To(ContainSubstring("nonexistent"))
		})
	})

	Context("mode validation", func() {
		It("should fail when a mode has no required components", func() {
			_, err := parseAndValidateConfig([]byte(NoRequiredComponentsYAML))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("no required components"))
		})

		It("should fail when a mode references undeclared component", func() {
			_, err := parseAndValidateConfig([]byte(UndeclaredComponentYAML))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("references undeclared component"))
		})

		It("should fail when a mode references undeclared optional component", func() {
			_, err := parseAndValidateConfig([]byte(UndeclaredOptionalComponentYAML))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("references undeclared optional component"))
			Expect(err.Error()).To(ContainSubstring("nonexistent"))
		})

		It("should fail when a component appears in both required and optional", func() {
			_, err := parseAndValidateConfig([]byte(RequiredAndOptionalComponentYAML))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("both required and optional"))
		})
	})

	It("should fail on malformed YAML", func() {
		_, err := parseAndValidateConfig([]byte(`version: "1.2.0`))
		Expect(err).To(HaveOccurred())
	})
})

var (
	ValidConfigYAML = `
version: "1.2.0"
minUpgradeVersion: "1.0.0"
modes:
  standard:
    components: [ovnkubeControlPlane, ovnkubeNode]
    optionalComponents:
      - name: ovnkubeIdentity
        enabledByDefault: true
components:
  - resourceName: ovnkubeControlPlane
    resourceType: Deployment
    containerImages:
      - name: default
        repository: ghcr.io/ovn-org/ovn-kubernetes
        tag: master
    containerImageMapping:
      default:
        - ovnkube-controller
  - resourceName: ovnkubeNode
    resourceType: DaemonSet
  - resourceName: ovnkubeIdentity
    resourceType: DaemonSet
    dependsOn: [ovnkubeControlPlane]
`

	NoResourceNameYAML = `
version: "1.2.0"
modes:
  standard:
    components: [ovnkubeNode]
components:
  - resourceName: ""
`

	NonExistentImageYAML = `
version: "1.2.0"
modes:
  standard:
    components: [ovnkubeNode]
components:
  - resourceName: ovnkubeNode
    resourceType: DaemonSet
    containerImages:
      - name: default
        repository: ghcr.io/ovn-org/ovn-kubernetes
    containerImageMapping:
      nonexistent:
        - container1
`

	NoRequiredComponentsYAML = `
version: "1.2.0"
modes:
  standard:
    components: []
components:
  - resourceName: ovnkubeNode
    resourceType: DaemonSet
`

	UndeclaredComponentYAML = `
version: "1.2.0"
modes:
  standard:
    components: [nonexistent]
components:
  - resourceName: ovnkubeNode
    resourceType: DaemonSet
`

	UndeclaredOptionalComponentYAML = `
version: "1.2.0"
modes:
  standard:
    components: [ovnkubeNode]
    optionalComponents:
      - name: nonexistent
components:
  - resourceName: ovnkubeNode
    resourceType: DaemonSet
`

	RequiredAndOptionalComponentYAML = `
version: "1.2.0"
modes:
  standard:
    components: [ovnkubeNode]
    optionalComponents:
      - name: ovnkubeNode
components:
  - resourceName: ovnkubeNode
    resourceType: DaemonSet
`

	MissingImageYAML = `
version: "1.2.0"
modes:
  standard:
    components: [ovnkubeControlPlane]
components:
  - resourceName: ovnkubeControlPlane
    resourceType: Deployment
    containerImageMapping:
      default:
        - container1
`

	DuplicateComponentNameYAML = `
version: "1.2.0"
modes:
  standard:
    components: [ovnkubeNode]
components:
  - resourceName: ovnkubeNode
    resourceType: DaemonSet
  - resourceName: ovnkubeNode
    resourceType: Deployment
`

	UndeclaredDependencyYAML = `
version: "1.2.0"
modes:
  standard:
    components: [ovnkubeControlPlane]
components:
  - resourceName: ovnkubeControlPlane
    resourceType: Deployment
    dependsOn: [nonexistent]
`
)
