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
		Expect(config.Modes[operatorv1alpha1.DeploymentModeStandard].OptionalComponents).To(ConsistOf(component.OvnkubeIdentity))

		cpComp := config.GetComponent(component.OvnkubeControlPlane)
		Expect(cpComp).NotTo(BeNil())
		Expect(cpComp.ResourceType).To(Equal("Deployment"))
		Expect(cpComp.ContainerImages).To(ConsistOf(EmbeddedContainerImage{
			Name:       "default",
			Repository: "ghcr.io/ovn-org/ovn-kubernetes",
			Tag:        "master",
		}))
		Expect(cpComp.ContainerImageMapping).To(HaveKeyWithValue("default", []string{"ovnkube-controller"}))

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
			_, err := parseAndValidateConfig([]byte(`version: "1.2.0" minUpgradeVersion: "invalid"`))
			Expect(err).To(HaveOccurred())
		})

		It("should fail when minUpgradeVersion equals version", func() {
			_, err := parseAndValidateConfig([]byte(`version: "1.2.0" minUpgradeVersion: "1.2.0"`))
			Expect(err).To(HaveOccurred())
		})

		It("should fail when minUpgradeVersion is higher than version", func() {
			_, err := parseAndValidateConfig([]byte(`version: "1.2.0" minUpgradeVersion: "1.3.0"`))
			Expect(err).To(HaveOccurred())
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

	Context("applyImageDefaults", func() {
		var originalRepo, originalTag, originalDigest string

		BeforeEach(func() {
			// Save original linker vars
			originalRepo = OvnKubeImageRepository
			originalTag = OvnKubeImageTag
			originalDigest = OvnKubeImageDigest
		})

		AfterEach(func() {
			// Restore original values
			OvnKubeImageRepository = originalRepo
			OvnKubeImageTag = originalTag
			OvnKubeImageDigest = originalDigest
		})

		It("should be a no-op when linker vars are unset", func() {
			OvnKubeImageRepository = ""
			OvnKubeImageTag = ""
			OvnKubeImageDigest = ""

			config, err := parseAndValidateConfig([]byte(ValidConfigYAML))
			Expect(err).ToNot(HaveOccurred())

			// Image should remain as declared in YAML
			cpComp := config.GetComponent(component.OvnkubeControlPlane)
			Expect(cpComp.ContainerImages).To(ConsistOf(EmbeddedContainerImage{
				Name:       "default",
				Repository: "ghcr.io/ovn-org/ovn-kubernetes",
				Tag:        "master",
			}))
		})

		It("should override default image when linker vars are set", func() {
			OvnKubeImageRepository = "quay.io/ovn-kubernetes/ovn-kube"
			OvnKubeImageTag = "v1.2.3"
			OvnKubeImageDigest = "abc123"

			config, err := parseAndValidateConfig([]byte(ValidConfigYAML))
			Expect(err).ToNot(HaveOccurred())

			cpComp := config.GetComponent(component.OvnkubeControlPlane)
			Expect(cpComp.ContainerImages).To(ConsistOf(EmbeddedContainerImage{
				Name:       "default",
				Repository: "quay.io/ovn-kubernetes/ovn-kube",
				Tag:        "v1.2.3",
				SHA256:     "abc123",
			}))
		})

		It("should strip sha256: prefix from digest", func() {
			OvnKubeImageRepository = "quay.io/ovn-kubernetes/ovn-kube"
			OvnKubeImageTag = "v1.2.3"
			OvnKubeImageDigest = "sha256:abc123def456"

			config, err := parseAndValidateConfig([]byte(ValidConfigYAML))
			Expect(err).ToNot(HaveOccurred())

			cpComp := config.GetComponent(component.OvnkubeControlPlane)
			Expect(cpComp.ContainerImages).To(ContainElement(HaveField("SHA256", "abc123def456")))
		})

		It("should add default image if missing but referenced in mapping", func() {
			OvnKubeImageRepository = "quay.io/ovn-kubernetes/ovn-kube"
			OvnKubeImageTag = "v1.2.3"
			OvnKubeImageDigest = "abc123"

			// Component with no default image in containerImages, but references it in mapping
			yamlWithMissingImage := `
version: "1.2.0"
modes:
  standard:
    components: [testComponent]
components:
  - resourceName: testComponent
    resourceType: Deployment
    containerImages: []
    containerImageMapping:
      default:
        - container1
`

			config, err := parseAndValidateConfig([]byte(yamlWithMissingImage))
			Expect(err).ToNot(HaveOccurred())

			testComp := config.GetComponent("testComponent")
			Expect(testComp.ContainerImages).To(ConsistOf(EmbeddedContainerImage{
				Name:       "default",
				Repository: "quay.io/ovn-kubernetes/ovn-kube",
				Tag:        "v1.2.3",
				SHA256:     "abc123",
			}))
		})

		It("should not touch components without default image mapping", func() {
			OvnKubeImageRepository = "quay.io/ovn-kubernetes/ovn-kube"
			OvnKubeImageTag = "v1.2.3"
			OvnKubeImageDigest = "abc123"

			// Component with custom image (not "default")
			yamlWithCustomImage := `
version: "1.2.0"
modes:
  standard:
    components: [customComponent]
components:
  - resourceName: customComponent
    resourceType: Deployment
    containerImages:
      - name: custom
        repository: example.com/custom-image
        tag: latest
    containerImageMapping:
      custom:
        - container1
`

			config, err := parseAndValidateConfig([]byte(yamlWithCustomImage))
			Expect(err).ToNot(HaveOccurred())

			customComp := config.GetComponent("customComponent")
			// Should keep custom image unchanged
			Expect(customComp.ContainerImages).To(ConsistOf(EmbeddedContainerImage{
				Name:       "custom",
				Repository: "example.com/custom-image",
				Tag:        "latest",
			}))
		})
	})
})

var (
	ValidConfigYAML = `
version: "1.2.0"
minUpgradeVersion: "1.0.0"
modes:
  standard:
    components: [ovnkubeControlPlane, ovnkubeNode]
    optionalComponents: [ovnkubeIdentity]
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
    optionalComponents: [nonexistent]
components:
  - resourceName: ovnkubeNode
    resourceType: DaemonSet
`

	RequiredAndOptionalComponentYAML = `
version: "1.2.0"
modes:
  standard:
    components: [ovnkubeNode]
    optionalComponents: [ovnkubeNode]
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
)
