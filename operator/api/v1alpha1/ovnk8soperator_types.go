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
// +kubebuilder:validation:XValidation:rule="!has(self.featureGates) || !has(self.featureGates.routing) || !has(self.featureGates.routing.evpn) || !self.featureGates.routing.evpn.enabled || self.gatewayMode == 'local'",message="featureGates.routing.evpn requires gatewayMode to be 'local'; otherwise EVPN never activates"
type OVNK8sOperatorSpec struct {
	// Namespace specifies the target namespace for OVN-Kubernetes resources.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.namespace is immutable; delete and recreate the CR to use a different namespace"
	Namespace string `json:"namespace"`

	// HostNetworkNamespace is the namespace used to classify host-network pod
	// traffic for NetworkPolicy and multicast address-set matching. The operator
	// creates it if it does not already exist and never adopts or deletes an
	// existing namespace; a platform layer (e.g. OpenShift's CNO) that creates
	// it with its own labels and policies remains its owner.
	// +optional
	// +kubebuilder:default=ovn-host-network
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	HostNetworkNamespace string `json:"hostNetworkNamespace,omitempty"`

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

	// V4JoinSubnet specifies the IPv4 join subnet (e.g., "100.64.0.0/16").
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == '' || (isCIDR(self) && cidr(self).ip().family() == 4)",message="must be a valid IPv4 CIDR"
	V4JoinSubnet string `json:"v4JoinSubnet,omitempty"`

	// V6JoinSubnet specifies the IPv6 join subnet (e.g., "fd98::/64").
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == '' || (isCIDR(self) && cidr(self).ip().family() == 6)",message="must be a valid IPv6 CIDR"
	V6JoinSubnet string `json:"v6JoinSubnet,omitempty"`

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

	// EmptyLbEvents enables monitoring of empty load balancer events.
	// +optional
	EmptyLbEvents *bool `json:"emptyLbEvents,omitempty"`

	// EnableCoredump enables coredump collection by setting GOTRACEBACK=crash
	// on OVN-Kubernetes containers. Useful for debugging Go panics.
	// +optional
	EnableCoredump *bool `json:"enableCoredump,omitempty"`

	// Metrics defines metrics settings shared by the deployed OVN-Kubernetes
	// components.
	// +optional
	Metrics *MetricsConfig `json:"metrics,omitempty"`

	// Components defines optional per-component configuration overrides.
	// Templates use template-level fallbacks for any field left unset.
	// +optional
	Components *ComponentsSpec `json:"components,omitempty"`

	// Interconnect configures multi-zone interconnect transit subnets.
	// +optional
	Interconnect *InterconnectSpec `json:"interconnect,omitempty"`

	// FeatureGates defines OVN-Kubernetes feature gates to enable.
	// Each gate is a typed pointer field. Gates that toggle actual behavior
	// embed FeatureGateSpec, which provides an Enabled field that defaults to
	// true. Enabled can be set to false to explicitly disable a gate that is
	// present. Pure grouping fields have no Enabled field so their own presence
	// enables nothing, only the gates set inside of them.
	// +optional
	FeatureGates *FeatureGates `json:"featureGates,omitempty"`
}

// MetricsConfig defines metrics settings for OVN-Kubernetes.
type MetricsConfig struct {
	// IP is the address the standard node and control-plane metrics servers bind
	// to. When empty, the components use their built-in default.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == '' || isIP(self)",message="must be a valid IP address"
	IP string `json:"ip,omitempty"`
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

	// Logging configures this component's log verbosity and file rotation.
	// +optional
	Logging *LogConfig `json:"logging,omitempty"`
}

// LogConfig configures log verbosity and file rotation, matching ovnkube's
// own --loglevel/--logfile-max* flags and their defaults.
type LogConfig struct {
	// Level sets the klog verbosity level. Defaults to 4 when unset.
	// +optional
	// +kubebuilder:validation:Minimum=0
	Level *int32 `json:"level,omitempty"`

	// FileMaxSize is the maximum log file size in megabytes before rotation.
	// Defaults to 100 when unset.
	// +optional
	// +kubebuilder:validation:Minimum=1
	FileMaxSize *int32 `json:"fileMaxSize,omitempty"`

	// FileMaxBackups is the maximum number of rotated log files to retain.
	// Defaults to 5 when unset.
	// +optional
	// +kubebuilder:validation:Minimum=0
	FileMaxBackups *int32 `json:"fileMaxBackups,omitempty"`

	// FileMaxAge is the maximum number of days to retain rotated log files.
	// Defaults to 5 when unset.
	// +optional
	// +kubebuilder:validation:Minimum=0
	FileMaxAge *int32 `json:"fileMaxAge,omitempty"`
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

	// Tolerations specifies the pod's tolerations. An explicit empty list
	// opts out of the renderer's default catch-all toleration; omitting the
	// field keeps it. omitempty is deliberately absent: it would drop an
	// explicit empty slice the same as a nil one, making the two
	// indistinguishable once rendered.
	// +optional
	Tolerations []corev1.Toleration `json:"tolerations"`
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

// FeatureGates defines OVN-Kubernetes feature gates.
// +kubebuilder:validation:XValidation:rule="!has(self.noOverlay) || !self.noOverlay.enabled || (has(self.routing) && has(self.routing.routeAdvertisements) && self.routing.routeAdvertisements.enabled)",message="noOverlay requires routing.routeAdvertisements to be set; ovnkube fails to start otherwise"
type FeatureGates struct {
	// UserDefinedNetworks enables user-defined network segmentation (UDN)
	// and groups the UDN-related gates and settings.
	// +optional
	UserDefinedNetworks *UserDefinedNetworksSpec `json:"userDefinedNetworks,omitempty"`

	// Routing groups the routing-related gates. Setting the group alone
	// enables nothing; enable the individual gates inside it.
	// +optional
	Routing *RoutingSpec `json:"routing,omitempty"`

	// NoOverlay enables no-overlay mode for the default network. Requires
	// routing.routeAdvertisements to be set; ovnkube fails to start otherwise.
	// +optional
	NoOverlay *NoOverlaySpec `json:"noOverlay,omitempty"`

	// Egress groups the egress-related gates. Setting the group alone
	// enables nothing; enable the individual gates inside it.
	// +optional
	Egress *EgressSpec `json:"egress,omitempty"`

	// NetworkPolicy groups the network-policy-related gates. Setting the
	// group alone enables nothing; enable the individual gates inside it.
	// +optional
	NetworkPolicy *NetworkPolicySpec `json:"networkPolicy,omitempty"`

	// HybridOverlay enables hybrid overlay networking.
	// +optional
	HybridOverlay *FeatureGateSpec `json:"hybridOverlay,omitempty"`

	// MultiExternalGateway enables multiple external gateway support and the
	// AdminPolicyBasedExternalRoutes CRD.
	// +optional
	MultiExternalGateway *FeatureGateSpec `json:"multiExternalGateway,omitempty"`

	// PersistentIPs enables persistent IP addresses for VMs.
	// +optional
	PersistentIPs *FeatureGateSpec `json:"persistentIPs,omitempty"`

	// DNSNameResolver enables the DNSNameResolver CRD.
	// +optional
	DNSNameResolver *FeatureGateSpec `json:"dnsNameResolver,omitempty"`

	// NetworkQoS enables the NetworkQoS CRD.
	// +optional
	NetworkQoS *FeatureGateSpec `json:"networkQoS,omitempty"`

	// LFlowCache configures OVN logical flow caching.
	// +optional
	LFlowCache *LFlowCacheSpec `json:"lflowCache,omitempty"`

	// Multicast enables multicast support.
	// +optional
	Multicast *FeatureGateSpec `json:"multicast,omitempty"`

	// ServiceTemplateSupport enables the Service template CRD.
	// +optional
	ServiceTemplateSupport *FeatureGateSpec `json:"serviceTemplateSupport,omitempty"`

	// The identity webhook (ovnkubeIdentity) is deliberately NOT a feature
	// gate: it is an optional component, enabled via
	// spec.components.ovnkubeIdentity.enabled=true.
}

// FeatureGateSpec is embedded by every feature gate that toggles actual
// behavior. Presence of the containing pointer field enables the gate,
// since Enabled defaults to true. Enabled set to false becomes an explicit
// opt-out without removing the gate's other configuration.
type FeatureGateSpec struct {
	// Enabled controls whether this feature gate is active. Defaults to
	// true: setting the gate at all enables it unless Enabled is explicitly
	// set to false.
	// +kubebuilder:validation:Required
	// +kubebuilder:default=true
	Enabled bool `json:"enabled"`
}

// UserDefinedNetworksSpec enables UDN and groups its sub-gates and settings.
// Presence of the group enables user-defined network segmentation, unless
// Enabled is explicitly set to false.
type UserDefinedNetworksSpec struct {
	FeatureGateSpec `json:",inline"`

	// PreconfiguredAddresses enables pre-configured UDN IP addresses.
	// +optional
	PreconfiguredAddresses *FeatureGateSpec `json:"preconfiguredAddresses,omitempty"`

	// AdvertisedIsolationMode configures the UDN pod isolation mode.
	// +optional
	// +kubebuilder:validation:Enum=strict;loose
	AdvertisedIsolationMode string `json:"advertisedIsolationMode,omitempty"`

	// DynamicUDNAllocation enables dynamic UDN allocation.
	// +optional
	DynamicUDNAllocation *DynamicUDNAllocationSpec `json:"dynamicUDNAllocation,omitempty"`

	// NetworkConnect enables network connectivity features.
	// +optional
	NetworkConnect *FeatureGateSpec `json:"networkConnect,omitempty"`

	// Uplink enables uplink and uplink-state tracking. Requires user-defined
	// network segmentation; ovnkube fails to start otherwise.
	// +optional
	Uplink *FeatureGateSpec `json:"uplink,omitempty"`
}

// RoutingSpec groups the routing-related feature gates. Its own presence enables nothing.
// +kubebuilder:validation:XValidation:rule="!has(self.evpn) || !self.evpn.enabled || (has(self.routeAdvertisements) && self.routeAdvertisements.enabled)",message="evpn requires routeAdvertisements to be set; ovnkube fails to start otherwise"
type RoutingSpec struct {
	// RouteAdvertisements enables BGP route advertisement.
	// +optional
	RouteAdvertisements *RouteAdvertisementsSpec `json:"routeAdvertisements,omitempty"`

	// EVPN enables EVPN protocol support. Requires routeAdvertisements to be
	// set and gatewayMode to be "local"; otherwise ovnkube fails to start, or
	// silently never activates EVPN, respectively.
	// +optional
	EVPN *FeatureGateSpec `json:"evpn,omitempty"`
}

// RouteAdvertisementsSpec configures BGP route advertisement.
type RouteAdvertisementsSpec struct {
	FeatureGateSpec `json:",inline"`

	// AdvertiseDefaultNetwork advertises the default pod network by creating
	// a RouteAdvertisements object selecting the default network.
	// +optional
	AdvertiseDefaultNetwork *bool `json:"advertiseDefaultNetwork,omitempty"`
}

// EgressSpec groups the egress-related feature gates. Its own presence enables nothing.
type EgressSpec struct {
	// IP enables EgressIP CRD support.
	// +optional
	IP *EgressIPSpec `json:"ip,omitempty"`

	// Firewall enables EgressFirewall CRD support.
	// +optional
	Firewall *FeatureGateSpec `json:"firewall,omitempty"`

	// Qos enables EgressQoS CRD support.
	// +optional
	Qos *FeatureGateSpec `json:"qos,omitempty"`

	// Service enables EgressService CRD support.
	// +optional
	Service *FeatureGateSpec `json:"service,omitempty"`
}

// NetworkPolicySpec groups the network-policy-related feature gates. Its own presence enables nothing.
type NetworkPolicySpec struct {
	// Admin enables the AdminNetworkPolicy CRD.
	// +optional
	Admin *FeatureGateSpec `json:"admin,omitempty"`

	// ICMP allows ICMP and ICMPv6 traffic to bypass network policy
	// enforcement.
	// +optional
	ICMP *FeatureGateSpec `json:"icmp,omitempty"`
}

// NoOverlaySpec configures no-overlay mode for the default network.
type NoOverlaySpec struct {
	FeatureGateSpec `json:",inline"`

	// Snat enables SNAT for outbound traffic in no-overlay mode.
	// When unset/false, outbound SNAT is disabled.
	// +optional
	Snat *bool `json:"snat,omitempty"`

	// ManagedRouting lets OVN-Kubernetes manage the pod network routing
	// via BGP. When unset, routing is unmanaged.
	// +optional
	ManagedRouting *NoOverlayManagedRoutingSpec `json:"managedRouting,omitempty"`
}

// NoOverlayManagedRoutingSpec configures OVN-Kubernetes-managed BGP routing
// for no-overlay networks.
type NoOverlayManagedRoutingSpec struct {
	FeatureGateSpec `json:",inline"`

	// ASNumber is the AS number used by the BGP speakers on each node for
	// their default VRF. Defaults to 64512.
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=4294967295
	// +kubebuilder:validation:Format=int64
	ASNumber *uint32 `json:"asNumber,omitempty"`

	// Topology configures the BGP peering topology. Defaults to full-mesh.
	// +optional
	// +kubebuilder:validation:Enum=full-mesh
	Topology string `json:"topology,omitempty"`

	// FrrNamespace is the namespace where FRR-K8s FRRConfiguration resources
	// are created. Defaults to frr-k8s-system.
	// +optional
	FrrNamespace string `json:"frrNamespace,omitempty"`
}

// InterconnectSpec configures multi-zone interconnect transit subnets.
type InterconnectSpec struct {
	// V4TransitSwitchSubnet specifies the IPv4 transit switch subnet for inter-zone communication.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == '' || (isCIDR(self) && cidr(self).ip().family() == 4)",message="must be a valid IPv4 CIDR"
	V4TransitSwitchSubnet string `json:"v4TransitSwitchSubnet,omitempty"`

	// V6TransitSwitchSubnet specifies the IPv6 transit switch subnet for inter-zone communication.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == '' || (isCIDR(self) && cidr(self).ip().family() == 6)",message="must be a valid IPv6 CIDR"
	V6TransitSwitchSubnet string `json:"v6TransitSwitchSubnet,omitempty"`
}

// EgressIPSpec defines configuration for the EgressIP feature gate.
type EgressIPSpec struct {
	FeatureGateSpec `json:",inline"`

	// HealthCheckPort specifies the port used for EgressIP node health checks.
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	HealthCheckPort *int32 `json:"healthCheckPort,omitempty"`
}

// DynamicUDNAllocationSpec defines configuration for the DynamicUDNAllocation feature gate.
type DynamicUDNAllocationSpec struct {
	FeatureGateSpec `json:",inline"`

	// DeletionGracePeriod specifies the grace period in seconds before deleting a dynamic UDN.
	// +optional
	// +kubebuilder:validation:Minimum=0
	DeletionGracePeriod *int32 `json:"deletionGracePeriod,omitempty"`
}

// LFlowCacheSpec defines configuration for the LFlow cache feature gate.
type LFlowCacheSpec struct {
	FeatureGateSpec `json:",inline"`

	// CacheLimit specifies the maximum number of logical flow cache entries.
	// +optional
	CacheLimit *int32 `json:"cacheLimit,omitempty"`

	// CacheLimitKb specifies the maximum logical flow cache size in kilobytes.
	// +optional
	CacheLimitKb *int32 `json:"cacheLimitKb,omitempty"`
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
