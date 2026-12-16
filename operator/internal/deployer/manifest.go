// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package deployer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"
	"sigs.k8s.io/controller-runtime/pkg/log"

	"github.com/ovn-kubernetes/ovn-kubernetes/operator/internal/render"
)

// decodedManifest pairs a rendered manifest's identifying metadata with its
// decoded object, so later deploy phases never reparse the YAML.
type decodedManifest struct {
	Object       *unstructured.Unstructured
	FileName     string
	TemplatePath string
}

// ClassifiedManifests groups decoded manifests by their Kubernetes resource type (Kind)
type ClassifiedManifests map[string][]decodedManifest

// classifyManifests decodes each manifest once and groups the results by
// resource type (Kind)
func (d *resourceDeployer) classifyManifests(ctx context.Context, manifests []*render.RenderedManifest) (ClassifiedManifests, error) {
	logger := log.FromContext(ctx)
	classified := make(ClassifiedManifests)

	logger.V(2).Info("Classifying manifests", "manifestCount", len(manifests))

	for _, manifest := range manifests {
		obj, err := decodeManifest(manifest)
		if err != nil {
			logger.Error(err, "Failed to decode manifest", "manifest", manifest.FileName, "templatePath", manifest.TemplatePath)
			return nil, fmt.Errorf("failed to decode manifest %s: %w", manifest.FileName, err)
		}

		resourceType := obj.GetKind()

		// A kind missing from ResourceOrder is never visited by the ordered deploy loop, so the rendered manifest
		// would be silently dropped. Fail fast instead so the gap is caught at deploy time.
		if !IsKnownResourceType(resourceType) {
			return nil, fmt.Errorf("manifest %s has resource type %q which is missing from ResourceOrder; add it to deployer/ordering.go",
				manifest.FileName, resourceType)
		}

		classified[resourceType] = append(classified[resourceType], decodedManifest{
			Object:       obj,
			FileName:     manifest.FileName,
			TemplatePath: manifest.TemplatePath,
		})
		logger.V(3).Info("Classified manifest", "manifest", manifest.FileName, "resourceType", resourceType)
	}

	// Log summary of classification
	if logger.V(2).Enabled() {
		for resourceType, resources := range classified {
			logger.V(2).Info("Resource type summary", "resourceType", resourceType, "count", len(resources))
		}
	}

	return classified, nil
}

// decodeManifest parses a rendered manifest's YAML content into an unstructured object.
func decodeManifest(manifest *render.RenderedManifest) (*unstructured.Unstructured, error) {
	// Skip empty manifests
	content := strings.TrimSpace(manifest.Content)
	if content == "" {
		return nil, errors.New("empty manifest content")
	}

	obj := &unstructured.Unstructured{}
	decoder := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)

	if _, _, err := decoder.Decode([]byte(content), nil, obj); err != nil {
		return nil, fmt.Errorf("failed to decode YAML: %w", err)
	}

	if obj.GetKind() == "" {
		return nil, errors.New("missing 'kind' field in manifest")
	}

	return obj, nil
}
