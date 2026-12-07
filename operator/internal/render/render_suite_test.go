package render_test

import (
	"testing"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/component"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/defaults"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestRender(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Render Suite")
}

func newEmbeddedConfig() *defaults.EmbeddedConfig {
	return &defaults.EmbeddedConfig{
		Version:           "1.4.0",
		MinUpgradeVersion: "1.0.0",
		Modes: map[operatorv1alpha1.DeploymentMode]defaults.EmbeddedMode{
			operatorv1alpha1.DeploymentModeStandard: {
				Components: []string{component.OvnkubeControlPlane, component.OvnkubeNode},
				OptionalComponents: []defaults.OptionalComponent{
					{
						Name: component.OvnkubeIdentity,
					},
				},
			},
		},
		Components: []defaults.EmbeddedComponent{
			{
				ResourceName: component.OvnkubeControlPlane,
				ResourceType: "Deployment",
				ContainerImages: []defaults.EmbeddedContainerImage{
					{
						Name: defaults.DefaultImageName, Repository: "example.io/ovnkube", Tag: "v1.0", SHA256: "abc123",
					},
				},
				ContainerImageMapping: map[string][]string{
					defaults.DefaultImageName: {"ovnkubeClusterManager"},
				},
			},
			{
				ResourceName: component.OvnkubeNode,
				ResourceType: "DaemonSet",
				DependsOn:    []string{component.OvnkubeControlPlane},
				ContainerImages: []defaults.EmbeddedContainerImage{
					{
						Name: defaults.DefaultImageName, Repository: "example.io/ovnkube", Tag: "v1.0", SHA256: "abc123",
					},
				},
				ContainerImageMapping: map[string][]string{
					defaults.DefaultImageName: {"nbOvsdb", "sbOvsdb", "ovnNorthd", "ovnController", "ovnkubeController"},
				},
			},
			{
				ResourceName: component.OvnkubeIdentity,
				ResourceType: "Deployment",
				ContainerImages: []defaults.EmbeddedContainerImage{
					{
						Name: defaults.DefaultImageName, Repository: "example.io/ovnkube", Tag: "v1.1",
					},
				},
				ContainerImageMapping: map[string][]string{
					defaults.DefaultImageName: {"ovnkubeIdentity"},
				},
			},
		},
	}
}
