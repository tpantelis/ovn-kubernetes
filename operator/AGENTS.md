# ovnk8s-operator - AI Agent Guide

## Project Structure

**Single-group layout (default):**
```
cmd/main.go                    Manager entry (registers controllers/webhooks)
api/<version>/*_types.go       CRD schemas (+kubebuilder markers)
api/<version>/zz_generated.*   Auto-generated (DO NOT EDIT)
internal/controller/*          Reconciliation logic
internal/webhook/*             Validation/defaulting (if present)
config/crd/bases/*             Generated CRDs (DO NOT EDIT)
config/rbac/role.yaml          Generated RBAC (DO NOT EDIT)
config/samples/*               Example CRs (edit these)
Makefile                       Build/test/deploy commands
PROJECT                        Kubebuilder metadata Auto-generated (DO NOT EDIT)
```

**Multi-group layout** (for projects with multiple API groups):
```
api/<group>/<version>/*_types.go       CRD schemas by group
internal/controller/<group>/*          Controllers by group
internal/webhook/<group>/<version>/*   Webhooks by group and version (if present)
```

Multi-group layout organizes APIs by group name (e.g., `batch`, `apps`). Check the `PROJECT` file for `multigroup: true`.

**To convert to multi-group layout:**
1. Run: `kubebuilder edit --multigroup=true`
2. Move APIs: `mkdir -p api/<group> && mv api/<version> api/<group>/`
3. Move controllers: `mkdir -p internal/controller/<group> && mv internal/controller/*.go internal/controller/<group>/`
4. Move webhooks (if present): `mkdir -p internal/webhook/<group> && mv internal/webhook/<version> internal/webhook/<group>/`
5. Update import paths in all files
6. Fix `path` in `PROJECT` file for each resource
7. Update test suite CRD paths (add one more `..` to relative paths)

## Critical Rules

### Never Edit These (Auto-Generated)
- `config/crd/bases/*.yaml` - from `make manifests`
- `config/rbac/role.yaml` - from `make manifests`
- `config/webhook/manifests.yaml` - from `make manifests`
- `**/zz_generated.*.go` - from `make generate`
- `PROJECT` - from `kubebuilder [OPTIONS]`

### Never Remove Scaffold Markers
Do NOT delete `// +kubebuilder:scaffold:*` comments. CLI injects code at these markers.

### Keep Project Structure
Do not move files around. The CLI expects files in specific locations.

### Always Use CLI Commands
Always use `kubebuilder create api` and `kubebuilder create webhook` to scaffold. Do NOT create files manually.

### E2E Tests Require an Isolated Kind Cluster
The e2e tests are designed to validate the solution in an isolated environment (similar to GitHub Actions CI).
Ensure you run them against a dedicated [Kind](https://kind.sigs.k8s.io/) cluster (not your “real” dev/prod cluster).

## After Making Changes

**After editing `*_types.go` or markers:**
```
make manifests  # Regenerate CRDs/RBAC from markers
make generate   # Regenerate DeepCopy methods
```

**After editing `*.go` files:**
```
make lint-fix   # Auto-fix code style
make test       # Run unit tests
```

## CLI Commands Cheat Sheet

### Create API (your own types)
```bash
kubebuilder create api --group <group> --version <version> --kind <Kind>
```

### Deploy Image Plugin (scaffold to deploy/manage ANY container image)

Generate a controller that deploys and manages a container image (nginx, redis, memcached, your app, etc.):

```bash
# Example: deploying memcached
kubebuilder create api --group example.com --version v1alpha1 --kind Memcached \
  --image=memcached:alpine \
  --plugins=deploy-image.go.kubebuilder.io/v1-alpha
```

Scaffolds good-practice code: reconciliation logic, status conditions, finalizers, RBAC. Use as a reference implementation.


### Create Webhooks
```bash
# Validation + defaulting
kubebuilder create webhook --group <group> --version <version> --kind <Kind> \
  --defaulting --programmatic-validation

# Conversion webhook (for multi-version APIs)
kubebuilder create webhook --group <group> --version v1 --kind <Kind> \
  --conversion --spoke v2
```

### Controller for Core Kubernetes Types
```bash
# Watch Pods
kubebuilder create api --group core --version v1 --kind Pod \
  --controller=true --resource=false

# Watch Deployments
kubebuilder create api --group apps --version v1 --kind Deployment \
  --controller=true --resource=false
```

### Controller for External Types (e.g., from other operators)

Watch resources from external APIs (cert-manager, Argo CD, Istio, etc.):

```bash
# Example: watching cert-manager Certificate resources
kubebuilder create api \
  --group cert-manager --version v1 --kind Certificate \
  --controller=true --resource=false \
  --external-api-path=github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1 \
  --external-api-domain=io \
  --external-api-module=github.com/cert-manager/cert-manager
```

**Note:** Use `--external-api-module=<module>@<version>` only if you need a specific version. Otherwise, omit `@<version>` to use what's in go.mod.

### Webhook for External Types

```bash
# Example: validating external resources
kubebuilder create webhook \
  --group cert-manager --version v1 --kind Issuer \
  --defaulting \
  --external-api-path=github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1 \
  --external-api-domain=io \
  --external-api-module=github.com/cert-manager/cert-manager
```

## Testing & Development

```bash
make test              # Run unit tests (uses fake client)
make run               # Run locally (uses current kubeconfig context)
```

Tests use **Ginkgo + Gomega** (BDD style). Controller reconcile tests use a fake client. Check `internal/controller/controller_suite_test.go` for test setup.

## Deployment Workflow

```bash
# 1. Regenerate manifests
make manifests generate

# 2. Build & deploy
export IMG=<registry>/<project>:tag
make docker-build docker-push IMG=$IMG  # Or: kind load docker-image $IMG --name <cluster>
make deploy IMG=$IMG

# 3. Test
kubectl apply -k config/samples/

# 4. Debug
kubectl logs -n <project>-system deployment/<project>-controller-manager -c manager -f
```

### API Design

**Key markers for** `api/<version>/*_types.go`:

```go
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"

// On fields:
// +kubebuilder:validation:Required
// +kubebuilder:validation:Minimum=1
// +kubebuilder:validation:MaxLength=100
// +kubebuilder:validation:Pattern="^[a-z]+$"
// +kubebuilder:default="value"
```

- **Use** `metav1.Condition` for status (not custom string fields)
- **Use predefined types**: `metav1.Time` instead of `string` for dates
- **Follow K8s API conventions**: Standard field names (`spec`, `status`, `metadata`)

### Controller Design

**RBAC markers in** `internal/controller/*_controller.go`:

```go
// +kubebuilder:rbac:groups=mygroup.example.com,resources=mykinds,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=mygroup.example.com,resources=mykinds/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=mygroup.example.com,resources=mykinds/finalizers,verbs=update
// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
```

**Implementation rules:**
- **Idempotent reconciliation**: Safe to run multiple times
- **Re-fetch before updates**: `r.Get(ctx, req.NamespacedName, obj)` before `r.Update` to avoid conflicts
- **Structured logging**: `log := log.FromContext(ctx); log.Info("msg", "key", val)`
- **Owner references**: Enable automatic garbage collection (`SetControllerReference`)
- **Watch secondary resources**: Use `.Owns()` or `.Watches()`, not just `RequeueAfter`
- **Finalizers**: Clean up external resources (buckets, VMs, DNS entries)

### Logging

**Follow Kubernetes logging message style guidelines:**

- Start from a capital letter
- Do not end the message with a period
- Active voice: subject present (`"Deployment could not create Pod"`) or omitted (`"Could not create Pod"`)
- Past tense: `"Could not delete Pod"` not `"Cannot delete Pod"`
- Specify object type: `"Deleted Pod"` not `"Deleted"`
- Balanced key-value pairs

```go
log.Info("Starting reconciliation")
log.Info("Created Deployment", "name", deploy.Name)
log.Error(err, "Failed to create Pod", "name", name)
```

**Reference:** https://github.com/kubernetes/community/blob/master/contributors/devel/sig-instrumentation/logging.md#message-style-guidelines

### Webhooks
- **Create all types together**: `--defaulting --programmatic-validation --conversion`
- **When`--force`is used**: Backup custom logic first, then restore after scaffolding
- **For multi-version APIs**: Use hub-and-spoke pattern (`--conversion --spoke v2`)
  - Hub version: Usually oldest stable version (v1)
  - Spoke versions: Newer versions that convert to/from hub (v2, v3)
  - Example: `--group crew --version v1 --kind Captain --conversion --spoke v2` (v1 is hub, v2 is spoke)

### Learning from Examples

The **deploy-image plugin** scaffolds a complete controller following good practices. Use it as a reference implementation:

```bash
kubebuilder create api --group example --version v1alpha1 --kind MyApp \
  --image=<your-image> --plugins=deploy-image.go.kubebuilder.io/v1-alpha
```

Generated code includes: status conditions (`metav1.Condition`), finalizers, owner references, events, idempotent reconciliation.

## Distribution Options

### Option 1: YAML Bundle (Kustomize)

```bash
# Generate dist/install.yaml from Kustomize manifests
make build-installer IMG=<registry>/<project>:tag
```

**Key points:**
- The `dist/install.yaml` is generated from Kustomize manifests (CRDs, RBAC, Deployment)
- Commit this file to your repository for easy distribution
- Users only need `kubectl` to install (no additional tools required)

**Example:** Users install with a single command:
```bash
kubectl apply -f https://raw.githubusercontent.com/<org>/<repo>/<tag>/dist/install.yaml
```

### Option 2: Helm Chart

```bash
kubebuilder edit --plugins=helm/v2-alpha                      # Generates dist/chart/ (default)
kubebuilder edit --plugins=helm/v2-alpha --output-dir=charts  # Generates charts/chart/
```

**For development:**
```bash
make helm-deploy IMG=<registry>/<project>:<tag>          # Deploy manager via Helm
make helm-deploy IMG=$IMG HELM_EXTRA_ARGS="--set ..."    # Deploy with custom values
make helm-status                                         # Show release status
make helm-uninstall                                      # Remove release
make helm-history                                        # View release history
make helm-rollback                                       # Rollback to previous version
```

**For end users/production:**
```bash
helm install my-release ./<output-dir>/chart/ --namespace <ns> --create-namespace
```

**Important:** If you add webhooks or modify manifests after initial chart generation:
1. Backup any customizations in `<output-dir>/chart/values.yaml` and `<output-dir>/chart/manager/manager.yaml`
2. Re-run: `kubebuilder edit --plugins=helm/v2-alpha --force` (use same `--output-dir` if customized)
3. Manually restore your custom values from the backup

### Publish Container Image

```bash
export IMG=<registry>/<project>:<version>
make docker-build docker-push IMG=$IMG
```

## References

### Essential Reading
- **Kubebuilder Book**: https://book.kubebuilder.io (comprehensive guide)
- **controller-runtime FAQ**: https://github.com/kubernetes-sigs/controller-runtime/blob/main/FAQ.md (common patterns and questions)
- **Good Practices**: https://book.kubebuilder.io/reference/good-practices.html (why reconciliation is idempotent, status conditions, etc.)
- **Logging Conventions**: https://github.com/kubernetes/community/blob/master/contributors/devel/sig-instrumentation/logging.md#message-style-guidelines (message style, verbosity levels)

### API Design & Implementation
- **API Conventions**: https://github.com/kubernetes/community/blob/master/contributors/devel/sig-architecture/api-conventions.md
- **Operator Pattern**: https://kubernetes.io/docs/concepts/extend-kubernetes/operator/
- **Markers Reference**: https://book.kubebuilder.io/reference/markers.html

### Tools & Libraries
- **controller-runtime**: https://github.com/kubernetes-sigs/controller-runtime
- **controller-tools**: https://github.com/kubernetes-sigs/controller-tools
- **Kubebuilder Repo**: https://github.com/kubernetes-sigs/kubebuilder

## Package Index

This section documents the operator's internal packages and their responsibilities.

### `api/v1alpha1`

Kubernetes API types for the `OVNK8sOperator` CRD. Defines the spec fields, kubebuilder validation markers, immutability rules, and status conditions.

**Key types:**
- `OVNK8sOperator` - Main CR type
- `OVNK8sOperatorSpec` - Configuration: namespace, deploymentMode, networks, MTU, imagePullSecrets, components, interconnect
- `PodNetworkEntry` - Pod network CIDR with per-node host prefix
- `ComponentsSpec` - Per-component overrides: enabled state, container images
- `OptionalComponentSpec` - Extends ComponentSpec with `enabled` field for optional components
- `ComponentSpec` - Container image overrides for a component
- `ContainerImage` - Image override by logical name (repository, tag, sha256)
- `FeatureGates` - OVN-Kubernetes feature gates; see below

**Validation rules:**
- `namespace` - DNS label pattern, immutable after creation
- `deploymentMode` - Enum (standard/dpu), immutable after creation
- `serviceNetworks` - Dual-stack requires one IPv4 and one IPv6 CIDR
- `podNetworks[*].hostPrefix` - Must be larger than CIDR prefix; IPv4 max /32, IPv6 must be /64
- `interconnect.v4/v6TransitSwitchSubnet` - Must be a CIDR of the matching family
- `featureGates.routing.evpn` - CEL requires `routeAdvertisements` set and enabled (`routing`), and `gatewayMode: local` (`OVNK8sOperatorSpec`)
- `featureGates.noOverlay` - CEL requires `routing.routeAdvertisements` set and enabled

**Feature gates:**

`spec.featureGates` combines pointer presence with an explicit `enabled`
field. Gates that toggle real behavior embed `FeatureGateSpec`, which adds an
`Enabled bool` field defaulting to `true` via the CRD schema
(`+kubebuilder:default=true`): writing the gate at all enables it, and
`enabled: false` is an explicit opt-out that keeps the gate's other
configuration in place. Gates with no other configuration use
`*FeatureGateSpec` directly; gates with configuration embed it (`json:",inline"`)
alongside their own fields. Related gates are nested under a group
(`userDefinedNetworks`, `routing`, `egress`, `networkPolicy`).

Grouping types (`RoutingSpec`, `EgressSpec`, `NetworkPolicySpec`) do **not**
embed `FeatureGateSpec` — their own presence enables nothing, only the gates
set inside them. `userDefinedNetworks` is the one exception: it is itself a
gate as well as a group, so its own `enabled` controls UDN independently of
which UDN sub-gates are also set.

```yaml
spec:
  interconnect:
    v4TransitSwitchSubnet: 100.88.0.0/16    # pure config, not a feature gate; see below
  featureGates:
    egress:
      firewall: {}                      # enabled (defaults to enabled: true)
      qos:
        enabled: false                  # present but explicitly disabled
      ip:
        healthCheckPort: 9107           # enabled, with config
    routing:
      routeAdvertisements: {}           # required by evpn/noOverlay below
      evpn: {}                          # also requires spec.gatewayMode: local
    noOverlay: {}                       # requires routing.routeAdvertisements
```

**Cross-gate dependencies:** some gates only make sense in combination with
another gate or spec field — `ovnkube` fails to start, or the gate silently
never activates, otherwise. There are two ways to express this, chosen by
whether the dependent gate is conceptually a capability *of* its dependency:

- **Nest it** when the gate is a sub-capability of the thing it depends on
  (`userDefinedNetworks.uplink` requires `userDefinedNetworks` because uplink
  is a UDN capability). The type then makes the invalid combination
  unrepresentable, so no CEL rule has to re-state it.
- **Add a CEL rule** when the gate is its own independent feature that merely
  requires another gate as a precondition (`routing.evpn` and the top-level
  `noOverlay` both require `routing.routeAdvertisements`, but are not
  themselves route-advertisement features). CEL rules check `enabled`, not
  just presence, since `Enabled`, not presence, controls a gate — e.g.
  `RoutingSpec`'s rule: `!has(self.evpn) || !self.evpn.enabled ||
  (has(self.routeAdvertisements) && self.routeAdvertisements.enabled)`.

Because `Enabled` defaults via the CRD schema (`+kubebuilder:default=true`),
that default is only applied by real API server admission. Go code that
builds these structs directly — fake clients in unit tests, hand-built CR
fixtures — bypasses admission and sees the Go zero value (`false`) instead.
Tests that want a gate enabled must set `Enabled: true` explicitly rather
than relying on the schema default.

### `internal/component`

Component name constants used throughout the operator.

**Constants:**
- `Global` - Shared resources (namespace, RBAC)
- `OvnkubeControlPlane` - Control plane deployment
- `OvnkubeNode` - Node daemonset
- `OvnkubeIdentity` - Identity webhook (optional)
- `OvnkubeNodeDpuHost` - DPU host daemonset (optional)
- `OvnkubeNodeDpu` - DPU daemonset (optional)

### `internal/defaults`

Embedded configuration system that defines component composition, default images, and deployment modes.

**Purpose:**
- Load and validate `config.yaml` (embedded via go:embed)
- Resolve which components to deploy for a given deployment mode
- Apply build-time image defaults from linker flags
- Provide default container images and component metadata

**Key files:**
- `config.yaml` - Mode definitions (standard/dpu), components, optional components, default images
- `embedded_config.go` - Config loading, validation (semver, component refs), component resolution
- `images.go` - Build-time image stamping via -ldflags (OvnKubeImageRepository, OvnKubeImageTag, OvnKubeImageDigest)

**Image defaults:**
When built with `-ldflags`:
```bash
-X github.com/.../operator/internal/defaults.OvnKubeImageRepository=quay.io/ovn-org/ovn-kubernetes
-X github.com/.../operator/internal/defaults.OvnKubeImageTag=v1.2.3
-X github.com/.../operator/internal/defaults.OvnKubeImageDigest=sha256:abc123...
```
The `applyImageDefaults()` function overrides the "default" image in `config.yaml` with these stamped values.

**Component resolution:**
1. User specifies `deploymentMode` in CR (standard or dpu)
2. `ResolveComponents(cr)` returns the component list for that mode
3. Required components are always included
4. Optional components use `enabledByDefault` from config, overridden by `spec.components.<name>.enabled` in CR
   - `enabledByDefault: true` - Component deployed unless `spec.components.<name>.enabled: false`
   - `enabledByDefault: false` - Component not deployed unless `spec.components.<name>.enabled: true`

### `internal/render`

Template-based manifest renderer that generates Kubernetes YAML from Go templates.

**Purpose:**
- Render all component manifests from `templates/` directory
- Build template data from CR spec + embedded defaults
- Resolve container images: embedded defaults + CR overrides → repository/tag/sha256 maps
- Split multi-document YAML files into individual `RenderedManifest` objects

**Key files:**
- `template_renderer.go` - Core rendering logic, template functions
- `template_renderer_test.go` - Test fixtures, example templates, test cases

**Template directory layout:**
```
templates/
  global/                      # Namespace, shared resources (always rendered)
    # yaml files
  ovnkubeControlPlane/         # Component-specific templates
    # yaml files
  ovnkubeNode/
    # yaml files
  ovnkubeIdentity/             # Only rendered if component is enabled
    # yaml files
```

**Template data structure:**
Templates receive a flat map: the CR spec marshalled to JSON (so keys are the
spec's json tags), plus computed fields, with per-component data under
`components`.
```yaml
# CR spec fields, at top level (via structToMap)
namespace: "ovn-kubernetes"
deploymentMode: "standard"
k8sAPIServer: "https://172.25.0.2:6443"
mtu: 1400
imagePullSecrets: [{name: "my-secret"}]

# Computed fields
podNetworkCIDR: "10.244.0.0/16/24,fd00::/48/64"      # Comma-separated CIDR/hostPrefix
serviceNetworkCIDR: "10.96.0.0/16,fd00:10:96::/112"  # Comma-separated service CIDRs

# Pure config, not a feature gate — no "enabled" field.
interconnect:
  v4TransitSwitchSubnet: "100.88.0.0/16"

# Feature gates, exactly as spec.featureGates declares them. The renderer
# does not transform this tree; omitted gates are simply absent, and
# "enabled" reflects the CR as written, not a resolved/defaulted value
# unless it went through real API server admission (see note above).
featureGates:
  egress:
    firewall:
      enabled: true                                   # no other configuration

# Per-component data. Starts as spec.components (the user's overrides) and is
# enhanced in place with a "containers" key holding a resolved `image` string
# per container, kept separate from component-level settings like nodePlacement.
components:
  ovnkubeControlPlane:
    containers:
      ovnkubeClusterManager:
        image: "ghcr.io/ovn-org/ovn-kubernetes:master"
  ovnkubeNode:
    containers:
      ovnkubeController:
        image: "ghcr.io/ovn-org/ovn-kubernetes:master@sha256:abc123..."
```

A gate that embeds `FeatureGateSpec` is enabled only when its `enabled` field
is true, so templates test it with `get ... "enabled"` rather than `hasKey`:
`get` returns `""` (falsy) both when the gate is entirely absent and when it
is present with `enabled: false`, so a single check covers both. `hasKey` is
still the right check for pure grouping fields (`routing`, `egress`,
`networkPolicy`), which have no `enabled` of their own. Both functions are
nil-safe at any depth: if the CR sets no feature gates at all, `hasKey` is
false and `get` returns `""`, so a template default takes over.

```gotemplate
{{ if get .featureGates.egress.firewall "enabled" }}enable-egress-firewall=true{{ end }}
{{ if hasKey .featureGates "egress" }}egress group is present{{ end }}
{{ or (get .interconnect "v4TransitSwitchSubnet") "100.88.0.0/16" }}
```

The renderer deliberately knows nothing about individual gates — it cannot tell
a nested gate from a gate's configuration, and does not need to. Whoever adds a
gate to the `FeatureGates` type also writes the template that consumes it, and
the two agree because both follow the CR's own structure. See "Cross-gate
dependencies" above for when a dependency is expressed by nesting (making the
invalid combination unrepresentable) versus a CEL rule (independent gates with
a precondition on each other).

**Container image resolution:**
1. Start with **embedded defaults** from `config.yaml` (or build-time stamps from `images.go`)
2. Apply **CR overrides** from `spec.components.<componentName>.containerImages` by logical name
3. Use `containerImageMapping` to map logical image names to container names
4. Render the full image string: `repository:tag[@sha256:digest]`
5. Inject into template data as `.components.<componentName>.containers.<containerName>.image`

Example with CR override:
```yaml
# config.yaml defines:
containerImages:
  - name: default
    repository: ghcr.io/ovn-org/ovn-kubernetes
    tag: master
containerImageMapping:
  default: [ovnkubeClusterManager, ovnkubeController]

# CR overrides (containerImages is keyed by logical image name, not container name):
spec:
  components:
    ovnkubeControlPlane:
      containerImages:
        - name: default
          repository: quay.io/custom/ovn-kubernetes
          tag: v1.2.3

# Result in template data (CR override wins; "containers" is added by the renderer):
components:
  ovnkubeControlPlane:
    containers:
      ovnkubeClusterManager:
        image: "quay.io/custom/ovn-kubernetes:v1.2.3"
```

**Template functions:**
- `hasKey(map, key)` - Check if a key exists in a map; how optional components and pure grouping feature gate fields are tested (e.g., `{{ if hasKey .components "ovnkubeIdentity" }}`, `{{ if hasKey .featureGates "egress" }}`)
- `get(data, keys...)` - Safe nested map traversal, returns "" if any key missing; how feature gates that embed `FeatureGateSpec` are tested, via their `enabled` field (e.g., `{{ if get .featureGates.egress.firewall "enabled" }}`, `{{ get .interconnect "v4TransitSwitchSubnet" }}`)
- `toYaml(value)` - Serialize value to YAML string
- `indent(spaces, str)` - Prepend each line with N spaces
- `b64enc(str)` / `b64dec(str)` - Base64 encoding/decoding
- `includeRaw(path)` - Include file contents without template evaluation
