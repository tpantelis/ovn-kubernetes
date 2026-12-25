// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"text/template"

	"k8s.io/apimachinery/pkg/util/yaml"
	sigyaml "sigs.k8s.io/yaml"

	operatorv1alpha1 "github.com/ovn-kubernetes/ovn-kubernetes/operator/api/v1alpha1"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/component"
	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/defaults"
)

// RenderOptions carries per-reconcile values that are not derived from the CR.
type RenderOptions struct {
	// WebhookCABundle is the PEM CA cert injected into the ovnkube-identity
	// webhook configs' caBundle. Empty when identity is not enabled.
	WebhookCABundle string
}

// ConfigChecksumAnnotation is the pod-template annotation key components
// set to globalConfigChecksum, so they roll out when the global manifests
// they read once at startup (e.g. ovnkube-config) change.
const ConfigChecksumAnnotation = "k8s.ovn.org/config-checksum"

// TemplateData represents the data structure passed to templates
type TemplateData map[string]any

// RenderedManifest represents a single rendered template with metadata
type RenderedManifest struct {
	Content      string // The rendered YAML content
	TemplatePath string // Original template file path
	FileName     string // Base name of the template file
}

// ComponentManifest groups a component's rendered manifests. RenderAllTemplates
// returns an ordered array of these — global first, then the resolved
// components in embedded-config order — so callers can deploy in render order
// without re-deriving the component set or its ordering.
type ComponentManifest struct {
	Name      string
	Manifests []*RenderedManifest
}

// TemplateRenderer handles rendering of Kubernetes manifests from templates
type TemplateRenderer struct {
	templatesDir   string
	embeddedConfig *defaults.EmbeddedConfig
}

// NewTemplateRenderer creates a new TemplateRenderer instance
func NewTemplateRenderer(templatesDir string, embeddedConfig *defaults.EmbeddedConfig) *TemplateRenderer {
	return &TemplateRenderer{
		templatesDir:   templatesDir,
		embeddedConfig: embeddedConfig,
	}
}

// RenderAllTemplates renders all templates for all components and returns
// them as an ordered array of component groups: global manifests first (they
// create the ovnkube-config ConfigMap and shared RBAC that the component
// workloads read at startup), then the components resolved from the CR's
// deploymentMode and component overrides, in embedded-config order.
func (r *TemplateRenderer) RenderAllTemplates(cr *operatorv1alpha1.OVNK8sOperator, opts RenderOptions) ([]*ComponentManifest, error) {
	templateData, err := r.buildTemplateData(cr, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to build template data: %w", err)
	}

	var componentManifests []*ComponentManifest

	// Always render global templates first
	globalManifests, globalChecksum, err := r.renderGlobalTemplates(templateData)
	if err != nil {
		return nil, fmt.Errorf("failed to render global templates: %w", err)
	}
	if len(globalManifests) > 0 {
		componentManifests = append(componentManifests, &ComponentManifest{
			Name:      component.Global,
			Manifests: globalManifests,
		})
	}

	// Expose a checksum of all rendered global manifests so a component's pod template
	// can annotate itself with it to force a rollout when global ConfigMap data changes.
	templateData["globalConfigChecksum"] = globalChecksum

	// Resolve component set from the CR's deploymentMode + component overrides
	resolved, err := r.embeddedConfig.ResolveComponents(cr)
	if err != nil {
		return nil, fmt.Errorf("resolve components for mode %q: %w", cr.Spec.DeploymentMode, err)
	}

	// Process each resolved component
	for _, comp := range resolved {
		componentTemplateDir := filepath.Join(r.templatesDir, comp.ResourceName)

		info, err := os.Stat(componentTemplateDir)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, fmt.Errorf("resolved component %q has no template directory: %s", comp.ResourceName, componentTemplateDir)
			}
			return nil, fmt.Errorf("failed to access template directory %s: %w", componentTemplateDir, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("resolved component %q template path is not a directory: %s", comp.ResourceName, componentTemplateDir)
		}

		manifests, err := r.renderComponentTemplates(componentTemplateDir, templateData)
		if err != nil {
			return nil, fmt.Errorf("failed to render templates for component %s: %w", comp.ResourceName, err)
		}

		if len(manifests) > 0 {
			componentManifests = append(componentManifests, &ComponentManifest{
				Name:      comp.ResourceName,
				Manifests: manifests,
			})
		}
	}

	return componentManifests, nil
}

// buildTemplateData creates the template data structure from the CR + embedded config.
func (r *TemplateRenderer) buildTemplateData(cr *operatorv1alpha1.OVNK8sOperator, opts RenderOptions) (TemplateData, error) {
	// Template data map built from CR spec
	dataMap, err := structToMap(cr.Spec)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal global config: %w", err)
	}

	// Pre-compute comma-separated network CIDRs for templates
	dataMap["podNetworkCIDR"] = buildPodNetworkCIDR(cr.Spec.PodNetworks)
	dataMap["serviceNetworkCIDR"] = strings.Join(cr.Spec.ServiceNetworks, ",")

	// Note that spec.featureGates needs no special handling: structToMap
	// already exposes the tree at .featureGates exactly as the CR declares it,
	// and templates navigate it with hasKey (a gate is present) and get (its
	// settings). Keeping the shapes identical means the renderer never has to
	// know which fields are gates and which are their configuration.

	// Component data — images resolved from embedded config + CR overrides.
	// Iterates the resolved component set so disabled/out-of-mode components
	// don't leak into template data.
	resolved, err := r.embeddedConfig.ResolveComponents(cr)
	if err != nil {
		return nil, fmt.Errorf("resolve components for mode %q: %w", cr.Spec.DeploymentMode, err)
	}

	// dataMap["components"] came straight from the CR via structToMap, so it
	// may still list a component ResolveComponents excluded (e.g. an explicit
	// enabled: false override). Rebuild it from only the resolved set, carrying
	// over each one's override when present, so presence in template data
	// always means "in scope".
	rawComponents, _ := dataMap["components"].(map[string]any)
	resolvedComponents := make(map[string]any, len(resolved))
	dataMap["components"] = resolvedComponents

	// Enhance each component's data in dataMap["components"] with container images
	for _, comp := range resolved {
		if override, ok := rawComponents[comp.ResourceName]; ok {
			resolvedComponents[comp.ResourceName] = override
		}
		if err := r.enhanceComponentData(&comp, dataMap); err != nil {
			return nil, fmt.Errorf("failed to enhance data for component %s: %w", comp.ResourceName, err)
		}
	}

	// Inject the webhook CA bundle into the identity component data, when present.
	if opts.WebhookCABundle != "" {
		if componentsMap, ok := dataMap["components"].(map[string]any); ok {
			if identityData, ok := componentsMap[component.OvnkubeIdentity].(map[string]any); ok {
				identityData["webhookCABundle"] = opts.WebhookCABundle
			}
		}
	}

	return dataMap, nil
}

// enhanceComponentData enhances the component data in dataMap["components"].
func (r *TemplateRenderer) enhanceComponentData(comp *defaults.EmbeddedComponent, dataMap map[string]any) error {
	componentsMap := ensureMap(dataMap, "components")
	compData := ensureMap(componentsMap, comp.ResourceName)

	// Start with embedded defaults - convert structs to maps
	imagesByLogicalName := make(map[string]map[string]any)
	for _, img := range comp.ContainerImages {
		imagesByLogicalName[img.Name] = map[string]any{
			"repository": img.Repository,
			"tag":        img.Tag,
			"sha256":     img.SHA256,
		}
	}

	// Overlay from CR overrides already in compData
	if containerImages, ok := compData["containerImages"].([]any); ok {
		for _, imgData := range containerImages {
			if imgMap, ok := imgData.(map[string]any); ok {
				if name, ok := imgMap["name"].(string); ok {
					imagesByLogicalName[name] = imgMap
				}
			}
		}
		// Remove containerImages array - we'll inject per-container image strings instead
		delete(compData, "containerImages")
	}

	// Apply containerImageMapping to build per-container image strings
	for logicalName, containerNames := range comp.ContainerImageMapping {
		imageMap, ok := imagesByLogicalName[logicalName]
		if !ok {
			return fmt.Errorf("component %q: containerImageMapping references logical image %q, "+
				"but no matching containerImage was found in embedded config or CR overrides", comp.ResourceName, logicalName)
		}

		// Render full image string: repository:tag[@sha256:digest]
		imageStr := fmt.Sprintf("%s:%s", imageMap["repository"], imageMap["tag"])
		if sha256, ok := imageMap["sha256"].(string); ok && sha256 != "" {
			imageStr += "@sha256:" + sha256
		}

		for _, containerName := range containerNames {
			containerData := ensureMap(ensureMap(compData, "containers"), containerName)
			containerData["image"] = imageStr
		}
	}

	return nil
}

// ensureMap returns the map at the given key, creating it if it doesn't exist.
func ensureMap(parent map[string]any, key string) map[string]any {
	if val, ok := parent[key].(map[string]any); ok {
		return val
	}
	child := make(map[string]any)
	parent[key] = child
	return child
}

// buildPodNetworkCIDR joins pod network entries into a comma-separated string
// of "cidr/hostPrefix" pairs (e.g., "10.192.0.0/16/26,fd01::/48/64").
func buildPodNetworkCIDR(entries []operatorv1alpha1.PodNetworkEntry) string {
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = fmt.Sprintf("%s/%d", e.CIDR, e.HostPrefix)
	}
	return strings.Join(parts, ",")
}

// renderGlobalTemplates renders all templates in the global directory and
// returns a checksum of their combined content, so a component's pod
// template can annotate itself with it to force a rollout whenever any
// global manifest (ovnkube-config, container scripts, etc.) changes.
func (r *TemplateRenderer) renderGlobalTemplates(templateData TemplateData) ([]*RenderedManifest, string, error) {
	globalTemplateDir := filepath.Join(r.templatesDir, component.Global)

	info, err := os.Stat(globalTemplateDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", fmt.Errorf("required global template directory does not exist: %s", globalTemplateDir)
		}
		return nil, "", fmt.Errorf("failed to access global template directory %s: %w", globalTemplateDir, err)
	}
	if !info.IsDir() {
		return nil, "", fmt.Errorf("required global template path is not a directory: %s", globalTemplateDir)
	}

	manifests, err := r.renderComponentTemplates(globalTemplateDir, templateData)
	if err != nil {
		return nil, "", err
	}

	h := sha256.New()
	for _, m := range manifests {
		h.Write([]byte(m.Content))
	}

	return manifests, hex.EncodeToString(h.Sum(nil)), nil
}

// renderComponentTemplates renders all templates in a component's directory
func (r *TemplateRenderer) renderComponentTemplates(templateDir string, templateData TemplateData) ([]*RenderedManifest, error) {
	var manifests []*RenderedManifest

	err := filepath.Walk(templateDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if info.IsDir() || (!strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml")) {
			return nil
		}

		renderedContent, err := r.renderTemplate(path, templateData)
		if err != nil {
			return fmt.Errorf("failed to render template %s: %w", path, err)
		}

		individualManifests, err := r.splitYAMLDocuments(renderedContent)
		if err != nil {
			return err
		}

		for i, manifestContent := range individualManifests {
			if strings.TrimSpace(manifestContent) == "" {
				continue
			}

			manifest := &RenderedManifest{
				Content:      strings.TrimSpace(manifestContent),
				TemplatePath: path,
				FileName:     fmt.Sprintf("%s[%d]", filepath.Base(path), i),
			}
			manifests = append(manifests, manifest)
		}
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to walk template directory %s: %w", templateDir, err)
	}

	return manifests, nil
}

// renderTemplate renders a Go template file with the provided data
func (r *TemplateRenderer) renderTemplate(templatePath string, data TemplateData) (string, error) {
	templateContent, err := os.ReadFile(templatePath)
	if err != nil {
		return "", fmt.Errorf("failed to read template file %s: %w", templatePath, err)
	}

	tmpl, err := template.New(filepath.Base(templatePath)).
		Funcs(templateFuncs(r.templatesDir)).
		Parse(string(templateContent))
	if err != nil {
		return "", fmt.Errorf("failed to parse template %s: %w", templatePath, err)
	}

	// hasKey/get type-assert to map[string]any. TemplateData is a distinct-named type with that underlying type,
	// so a bare type assertion on the root dot fails even though the same assertion succeeds one level down.
	// Converting here keeps the root consistent with every nested field instead of making every map-consuming
	// template func special-case TemplateData.
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, map[string]any(data)); err != nil {
		return "", fmt.Errorf("failed to execute template %s: %w", templatePath, err)
	}

	return buf.String(), nil
}

// templateFuncs returns the template function map. includeRaw reads files
// relative to templatesDir without evaluating their contents. OpenInRoot
// prevents paths and symlinks from escaping that directory.
func templateFuncs(templatesDir string) template.FuncMap {
	return template.FuncMap{
		"includeRaw": func(path string) (string, error) {
			return includeRawTemplateFunc(path, templatesDir)
		},
		"b64enc": func(s string) string {
			return base64.StdEncoding.EncodeToString([]byte(s))
		},
		"b64dec": func(s string) string {
			data, err := base64.StdEncoding.DecodeString(s)
			if err != nil {
				return ""
			}
			return string(data)
		},
		// hasKey checks if a key exists in a map. Template data mirrors the CR,
		// so presence is how both optional components and feature gates are
		// tested: {{ if hasKey .components "ovnkubeIdentity" }},
		// {{ if hasKey .featureGates.egress "firewall" }}.
		"hasKey": func(m any, key string) bool {
			if mapVal, ok := m.(map[string]any); ok {
				_, exists := mapVal[key]
				return exists
			}
			return false
		},
		"get": getTemplateFunc,
		// isEnabled is the boolean counterpart of get, rendering "true"/"false"
		// — including "false" for a missing path — for boolean gate lookups.
		"isEnabled": isEnabledTemplateFunc,
		// isNil reports whether v is a true nil (unset), as opposed to a
		// non-nil zero-length slice/map from an explicit empty value. Go
		// template truthiness (with/if) can't tell these apart: both are
		// "empty". Usage: distinguishing an omitted list from `field: []`.
		"isNil": func(v any) bool {
			if v == nil {
				return true
			}
			rv := reflect.ValueOf(v)
			switch rv.Kind() {
			case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface:
				return rv.IsNil()
			default:
				return false
			}
		},
		// toYaml serializes a value to YAML string. Returns "" on error.
		// Usage: {{ .nodePlacement.affinity | toYaml | indent 8 }}
		"toYaml": func(v any) string {
			out, err := sigyaml.Marshal(v)
			if err != nil {
				return ""
			}
			return strings.TrimSuffix(string(out), "\n")
		},
		// indent prepends each line with N spaces.
		// Usage: {{ .data | toYaml | indent 8 }}
		"indent": func(spaces int, v string) string {
			pad := strings.Repeat(" ", spaces)
			return pad + strings.ReplaceAll(v, "\n", "\n"+pad)
		},
	}
}

// get safely traverses nested maps by keys, returning "" if any key is missing.
// Usage: get .components.ovnkubeNode "nodePlacement" "nodeSelector"
func getTemplateFunc(data any, keys ...string) any {
	current := data
	for _, key := range keys {
		m, ok := current.(map[string]any)
		if !ok || m == nil {
			return ""
		}
		current, ok = m[key]
		if !ok {
			return ""
		}
	}

	return current
}

// isEnabled traverses nested maps like get but with boolean semantics: it
// returns false when any key is missing and the found boolean's value
// otherwise, so templates render "true"/"false" and never "". Bash reads
// some boolean env vars as ${VAR:-true}, which treats "" as unset and would
// silently enable a gate the CR never set.
// Usage: isEnabled .featureGates.serviceTemplateSupport "enabled"
func isEnabledTemplateFunc(data any, keys ...string) bool {
	value, ok := getTemplateFunc(data, keys...).(bool)
	return ok && value
}

func includeRawTemplateFunc(path string, templatesDir string) (string, error) {
	file, err := os.OpenInRoot(templatesDir, path)
	if err != nil {
		return "", fmt.Errorf("failed to include raw template %q: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	content, err := io.ReadAll(file)
	if err != nil {
		return "", fmt.Errorf("failed to read raw template %q: %w", path, err)
	}

	return string(content), nil
}

// splitYAMLDocuments splits a YAML string containing multiple documents into individual documents.
// Uses YAMLReader to properly handle YAML document separators including those with comments
// (e.g., "--- # comment") and CRLF line endings.
func (r *TemplateRenderer) splitYAMLDocuments(yamlContent string) ([]string, error) {
	var result []string
	reader := yaml.NewYAMLReader(bufio.NewReader(strings.NewReader(yamlContent)))

	for {
		doc, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("failed to parse YAML document: %w", err)
		}

		docStr := strings.TrimSpace(string(doc))
		if docStr != "" {
			result = append(result, docStr)
		}
	}

	return result, nil
}

// structToMap converts any struct to map[string]any using JSON marshaling.
// JSON tags determine the key names. Nil/omitempty fields are excluded.
//
// Numbers decode as json.Number, not float64, so that templates print them as
// the CR wrote them. Go formats a float64 in scientific notation from 1e6 up,
// which would render a 4-byte BGP AS number of 4200000000 as "4.2e+09" and an
// lflow cache limit of 1048576 as "1.048576e+06" — neither of which the
// consuming component can parse. json.Number is a string type, so it prints
// verbatim; nothing in the templates does arithmetic on these values.
func structToMap(obj any) (map[string]any, error) {
	jsonBytes, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal struct: %w", err)
	}

	decoder := json.NewDecoder(bytes.NewReader(jsonBytes))
	decoder.UseNumber()

	var result map[string]any
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal to map: %w", err)
	}

	return result, nil
}
