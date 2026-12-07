// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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

// TemplateData represents the data structure passed to templates
type TemplateData map[string]any

// RenderedManifest represents a single rendered template with metadata
type RenderedManifest struct {
	Content      string // The rendered YAML content
	TemplatePath string // Original template file path
	FileName     string // Base name of the template file
}

// ComponentManifests maps component names to their rendered manifests
type ComponentManifests map[string][]*RenderedManifest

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

// RenderAllTemplates renders all templates for all components.
// Component list comes from the embedded config, not the CR.
func (r *TemplateRenderer) RenderAllTemplates(cr *operatorv1alpha1.OVNK8sOperator, opts RenderOptions) (ComponentManifests, error) {
	templateData, err := r.buildTemplateData(cr, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to build template data: %w", err)
	}

	componentManifests := make(ComponentManifests)

	// Always render global templates first
	globalManifests, err := r.renderGlobalTemplates(templateData)
	if err != nil {
		return nil, fmt.Errorf("failed to render global templates: %w", err)
	}
	if len(globalManifests) > 0 {
		componentManifests[component.Global] = globalManifests
	}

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
			componentManifests[comp.ResourceName] = manifests
		}
	}

	return componentManifests, nil
}

// buildTemplateData creates the template data structure from the CR + embedded config.
func (r *TemplateRenderer) buildTemplateData(cr *operatorv1alpha1.OVNK8sOperator, opts RenderOptions) (TemplateData, error) {
	data := make(TemplateData)

	// Global config — typed fields accessed directly as .global.v4JoinSubnet etc.
	globalMap, err := structToMap(cr.Spec)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal global config: %w", err)
	}

	// Pre-compute comma-separated network CIDRs for templates
	globalMap["podNetworkCIDR"] = buildPodNetworkCIDR(cr.Spec.PodNetworks)
	globalMap["serviceNetworkCIDR"] = strings.Join(cr.Spec.ServiceNetworks, ",")

	// Component data — images resolved from embedded config + CR overrides.
	// Iterates the resolved component set so disabled/out-of-mode components
	// don't leak into template data.
	resolved, err := r.embeddedConfig.ResolveComponents(cr)
	if err != nil {
		return nil, fmt.Errorf("resolve components for mode %q: %w", cr.Spec.DeploymentMode, err)
	}
	resolvedNames := make([]string, 0, len(resolved))
	for _, comp := range resolved {
		compData, err := r.buildComponentData(&comp, globalMap)
		if err != nil {
			return nil, fmt.Errorf("failed to build data for component %s: %w", comp.ResourceName, err)
		}
		data[comp.ResourceName] = compData
		resolvedNames = append(resolvedNames, comp.ResourceName)
	}
	// Surface the resolved component list so global/cross-component templates
	// can gate sections on whether a sibling is in scope (e.g. ovs-node RBAC).
	globalMap["components"] = resolvedNames

	data[component.Global] = globalMap

	// Inject the webhook CA bundle into the identity component data, when present.
	if opts.WebhookCABundle != "" {
		if comp, ok := data[component.OvnkubeIdentity].(map[string]any); ok {
			comp["webhookCABundle"] = opts.WebhookCABundle
		}
	}

	return data, nil
}

// buildComponentData creates the template data for a single component:
// 1. Builds base from embedded config defaults
// 2. Overlays component-specific overrides from CR (images, replicas, etc.)
// 3. Applies containerImageMapping to transform logical images into per-container data
func (r *TemplateRenderer) buildComponentData(comp *defaults.EmbeddedComponent, globalMap map[string]any) (map[string]any, error) {
	compData := make(map[string]any)

	// Start with embedded defaults - convert structs to maps
	imagesByLogicalName := make(map[string]map[string]any)
	for _, img := range comp.ContainerImages {
		imagesByLogicalName[img.Name] = map[string]any{
			"repository": img.Repository,
			"tag":        img.Tag,
			"sha256":     img.SHA256,
		}
	}

	// Overlay from globalMap - single pass through overrides
	if componentsMap, ok := globalMap["components"].(map[string]any); ok {
		if overrideMap, ok := componentsMap[comp.ResourceName].(map[string]any); ok {
			for key, value := range overrideMap {
				if key == "containerImages" {
					// Special handling: iterate array and use maps directly
					if imagesArray, ok := value.([]any); ok {
						for _, imgData := range imagesArray {
							if imgMap, ok := imgData.(map[string]any); ok {
								imagesByLogicalName[imgMap["name"].(string)] = imgMap
							}
						}
					}
				} else {
					// Direct overlay for other fields (replicas, enabled, etc.)
					compData[key] = value
				}
			}
		}
	}

	// Apply containerImageMapping to build per-container image data
	for logicalName, containerNames := range comp.ContainerImageMapping {
		imageMap, ok := imagesByLogicalName[logicalName]
		if !ok {
			return nil, fmt.Errorf("component %q: containerImageMapping references logical image %q, "+
				"but no matching containerImage was found in embedded config or CR overrides", comp.ResourceName, logicalName)
		}

		// Render full image string: repository:tag[@sha256:digest]
		imageStr := fmt.Sprintf("%s:%s", imageMap["repository"], imageMap["tag"])
		if sha256, ok := imageMap["sha256"].(string); ok && sha256 != "" {
			imageStr += "@sha256:" + sha256
		}

		for _, containerName := range containerNames {
			containerData, ok := compData[containerName].(map[string]any)
			if !ok {
				containerData = make(map[string]any)
				compData[containerName] = containerData
			}
			containerData["image"] = imageStr
		}
	}

	return compData, nil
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

// renderGlobalTemplates renders all templates in the global directory
func (r *TemplateRenderer) renderGlobalTemplates(templateData TemplateData) ([]*RenderedManifest, error) {
	globalTemplateDir := filepath.Join(r.templatesDir, component.Global)

	info, err := os.Stat(globalTemplateDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("required global template directory does not exist: %s", globalTemplateDir)
		}
		return nil, fmt.Errorf("failed to access global template directory %s: %w", globalTemplateDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("required global template path is not a directory: %s", globalTemplateDir)
	}

	return r.renderComponentTemplates(globalTemplateDir, templateData)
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

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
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
		"has": func(needle string, haystack any) bool {
			switch h := haystack.(type) {
			case []any:
				for _, v := range h {
					if str, ok := v.(string); ok && str == needle {
						return true
					}
				}
			case []string:
				if slices.Contains(h, needle) {
					return true
				}
			}
			return false
		},
		// get safely traverses nested maps by keys, returning "" if any key is missing.
		// Usage: get .global.featureGateConfig "interconnect" "v4TransitSwitchSubnet"
		"get": func(data any, keys ...string) any {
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
func structToMap(obj any) (map[string]any, error) {
	jsonBytes, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal struct: %w", err)
	}

	var result map[string]any
	if err := json.Unmarshal(jsonBytes, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal to map: %w", err)
	}

	return result, nil
}
