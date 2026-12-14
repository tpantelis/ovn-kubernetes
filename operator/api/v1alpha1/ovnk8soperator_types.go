// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

type DeploymentMode string

const (
	// DeploymentModeStandard is for clusters with standard components
	DeploymentModeStandard DeploymentMode = "standard"

	// DeploymentModeDPU is for clusters running on DPUs
	DeploymentModeDPU DeploymentMode = "dpu"
)

type GatewayMode string

const (
	// GatewayModeShared means traffic stays within the OVN/OVS datapath
	GatewayModeShared GatewayMode = "shared"

	// GatewayModeLocal means traffic leaves via the host networking stack
	GatewayModeLocal GatewayMode = "local"
)

// OVNK8sOperatorSpec defines the desired state of OVNK8sOperator
type OVNK8sOperatorSpec struct {
	// Namespace specifies the target namespace for OVN-Kubernetes resources.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.namespace is immutable; delete and recreate the CR to use a different namespace"
	Namespace string `json:"namespace"`

	// DeploymentMode selects the operator's deployment topology.
	// "standard" — conventional Interconnect deployment
	// "dpu" — DPU-side deployment
	//
	// Mode determines the component composition declared in the operator's  embedded config.
	//
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=standard;dpu
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.deploymentMode is immutable; delete and recreate the CR to change topology"
	DeploymentMode DeploymentMode `json:"deploymentMode"`

	// GatewayMode selects how pod traffic leaves the cluster.
	// "shared" — egress stays in the OVN/OVS datapath and leaves through the node's gateway bridge; hardware offloadable.
	// "local" — egress enters the host networking stack through the management port and follows the host's routes.
	// +optional
	// +kubebuilder:default=shared
	// +kubebuilder:validation:Enum=shared;local
	GatewayMode GatewayMode `json:"gatewayMode,omitempty"`

	// K8sAPIServer specifies the Kubernetes API server endpoint.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:XValidation:rule="isURL(self) && url(self).getHostname() != ''",message="must be an absolute URL including a host, e.g. https://10.0.0.1:6443"
	// +kubebuilder:validation:XValidation:rule="isURL(self) && (url(self).getScheme() == 'http' || url(self).getScheme() == 'https')",message="URL scheme must be http or https"
	K8sAPIServer string `json:"k8sAPIServer"`

	// PodNetworks specifies one or more pod network CIDRs with per-node host prefix.
	// Each entry defines a subnet range and the prefix length allocated to each node.
	// Multiple entries support dual-stack or multi-subnet configurations.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	PodNetworks []PodNetworkEntry `json:"podNetworks"`

	// ServiceNetworks specifies the service network CIDRs (e.g., ["10.96.0.0/12"]).
	// Single-stack: one entry. Dual-stack: two entries (one IPv4, one IPv6).
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=2
	// +kubebuilder:validation:XValidation:rule="self.all(cidr, isCIDR(cidr))",message="each entry must be a valid CIDR"
	// +kubebuilder:validation:XValidation:rule="size(self) != 2 || cidr(self[0]).ip().family() != cidr(self[1]).ip().family()",message="dual-stack requires one IPv4 and one IPv6 CIDR"
	// +kubebuilder:validation:items:MaxLength=48
	ServiceNetworks []string `json:"serviceNetworks"`

	// MTU specifies the maximum transmission unit for the overlay network.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Minimum=576
	MTU int32 `json:"mtu"`

	// ImagePullSecrets references Secrets in the operator's own namespace
	// that OVN-Kubernetes workload pods use to pull container images.
	//
	// The referenced Secrets are expected to be of type  kubernetes.io/dockerconfigjson, as created by
	// `kubectl create secret docker-registry` or equivalent.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self.all(s, has(s.name) && s.name != '')",message="imagePullSecrets entries must have a non-empty name"
	ImagePullSecrets []corev1.LocalObjectReference `json:"imagePullSecrets,omitempty"`

	// PropagateImagePullSecrets controls whether the controller copies each
	// Secret listed in ImagePullSecrets from the operator's namespace into
	// the workload namespace (ovn-kubernetes ns) on every reconcile.
	//
	// True (default) — the operator performs the copy. The source Secret must exist in the operator's own namespace.
	// False — the cluster admin guarantees that equivalent Secrets exist in the workload namespace (e.g. managed via GitOps or kubectl);
	// the operator leaves them untouched.
	// +kubebuilder:default=true
	// +optional
	PropagateImagePullSecrets *bool `json:"propagateImagePullSecrets,omitempty"`

	// Components defines optional per-component configuration overrides.
	// Templates use template-level fallbacks for any field left unset.
	// +optional
	Components *ComponentsSpec `json:"components,omitempty"`
}

type ComponentsSpec struct {
	// One field per component in the release configuration, with the same names.
	// Each field overrides only what it sets; everything else keeps the release's
	// defaults.
	OVNKubeControlPlane *ControlPlaneSpec      `json:"ovnkubeControlPlane,omitempty"`
	OVNKubeIdentity     *OptionalComponentSpec `json:"ovnkubeIdentity,omitempty"`
	OVNKubeNode         *OptionalComponentSpec `json:"ovnkubeNode,omitempty"`
	OVNKubeNodeDPUHost  *OptionalComponentSpec `json:"ovnkubeNodeDpuHost,omitempty"`
	OVNKubeNodeDPU      *ComponentSpec         `json:"ovnkubeNodeDpu,omitempty"`
}

type ComponentSpec struct {
	// ContainerImages specifies container image overrides for this component.
	// Each entry maps a logical image name to a repository, tag, and optional
	// digest. The only supported logical name currently is "default" (covers all
	// containers in the component). This can be extended to support multiple images.
	// +optional
	// +listType=map
	// +listMapKey=name
	ContainerImages []ContainerImage `json:"containerImages,omitempty"`

	// NodePlacement defines scheduling constraints for this component's pods.
	// +optional
	NodePlacement *NodePlacement `json:"nodePlacement,omitempty"`
}

type ControlPlaneSpec struct {
	ComponentSpec `json:",inline"`

	// Replicas sets the number of ovnkube-control-plane pods. Defaults to 1 when unset.
	// +optional
	// +kubebuilder:validation:Minimum=0
	Replicas *int32 `json:"replicas,omitempty"`
}

type OptionalComponentSpec struct {
	ComponentSpec `json:",inline"`
	Enabled       *bool `json:"enabled,omitempty"`
}

// ContainerImage specifies a container image by logical name.
type ContainerImage struct {
	// Name is the logical image name as declared by the operator's embedded config.
	// +kubebuilder:validation:Enum=default
	Name string `json:"name"`

	// Repository specifies the full image repository path (e.g., "ghcr.io/ovn-kubernetes/ovn-kubernetes/ovn-kube-ubuntu").
	// +kubebuilder:validation:MinLength=1
	Repository string `json:"repository"`

	// Tag specifies the image tag.
	// +kubebuilder:validation:MinLength=1
	Tag string `json:"tag"`

	// SHA256 specifies the image digest for content-addressable verification,
	// as 64 lowercase hex characters without the "sha256:" prefix.
	// +optional
	// +kubebuilder:validation:Pattern=`^([a-f0-9]{64})?$`
	SHA256 string `json:"sha256,omitempty"`
}

// NodePlacement defines scheduling constraints for component pods.
// Uses standard Kubernetes types for full scheduling expressiveness.
type NodePlacement struct {
	// NodeSelector is a selector which must match a node's labels for the pod to be scheduled on that node.
	// +optional
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// Affinity specifies the pod's scheduling constraints.
	// +optional
	Affinity *corev1.Affinity `json:"affinity,omitempty"`

	// Tolerations specifies the pod's tolerations.
	// +optional
	Tolerations []corev1.Toleration `json:"tolerations,omitempty"`
}

// PodNetworkEntry defines the pod network CIDR and per-node host prefix.
// +kubebuilder:validation:XValidation:rule="self.hostPrefix > cidr(self.cidr).prefixLength() && (cidr(self.cidr).ip().family() == 4 ? self.hostPrefix <= 32 : self.hostPrefix == 64)",message="hostPrefix must be larger than CIDR prefix; IPv4 max is /32, IPv6 must be /64"
type PodNetworkEntry struct {
	// CIDR specifies the pod network address range (e.g., "10.192.0.0/16").
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MaxLength=48
	// +kubebuilder:validation:XValidation:rule="isCIDR(self)",message="must be a valid CIDR"
	CIDR string `json:"cidr"`

	// HostPrefix specifies the subnet prefix length allocated to each node (e.g., 26).
	// Each node gets a /<hostPrefix> subnet from the CIDR for pod IPs.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=128
	HostPrefix int32 `json:"hostPrefix"`
}

// OVNK8sOperatorStatus defines the observed state of OVNK8sOperator.
type OVNK8sOperatorStatus struct {
	// INSERT ADDITIONAL STATUS FIELD - define observed state of cluster
	// Important: Run "make" to regenerate code after modifying this file

	// For Kubernetes API conventions, see:
	// https://github.com/kubernetes/community/blob/master/contributors/devel/sig-architecture/api-conventions.md#typical-status-properties

	// conditions represent the current state of the OVNK8sOperator resource.
	// Each condition has a unique type and reflects the status of a specific aspect of the resource.
	//
	// Standard condition types include:
	// - "Available": the resource is fully functional
	// - "Progressing": the resource is being created or updated
	// - "Degraded": the resource failed to reach or maintain its desired state
	//
	// The status of each condition is one of True, False, or Unknown.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status

// OVNK8sOperator is the Schema for the ovnk8soperators API
type OVNK8sOperator struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of OVNK8sOperator
	// +required
	Spec OVNK8sOperatorSpec `json:"spec"`

	// status defines the observed state of OVNK8sOperator
	// +optional
	Status OVNK8sOperatorStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// OVNK8sOperatorList contains a list of OVNK8sOperator
type OVNK8sOperatorList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []OVNK8sOperator `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &OVNK8sOperator{}, &OVNK8sOperatorList{})
		return nil
	})
}
