// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package provisioning owns the offline composition of EdgeX device profiles
// from reusable capability fragments and the offline conformance checks for
// vendor mapping templates. Everything here is pure data processing: no
// EdgeX SDK, transport, or hardware access is involved, so it runs under the
// hardware-free test policy.
package provisioning

import (
	"bytes"
	"fmt"
	"os"

	"github.com/edgexfoundry/device-robot/internal/robot"
	"gopkg.in/yaml.v3"
)

const (
	spdxComment      = "# Copyright (C) 2026 NereidAI\n# SPDX-License-Identifier: Apache-2.0\n\n"
	generatedComment = "# Generated from capability fragments by cmd/profilegen. Do not edit;\n# update the corresponding fragment under capabilities/ and run make profiles.\n\n"
)

// ResourceProperties carries the two profile properties every robot resource
// declares. EdgeX supports more, but the neutral surface only needs these.
type ResourceProperties struct {
	ValueType string `yaml:"valueType"`
	ReadWrite string `yaml:"readWrite"`
}

// Resource is one device resource declaration.
type Resource struct {
	Name        string             `yaml:"name"`
	Description string             `yaml:"description"`
	Properties  ResourceProperties `yaml:"properties"`
}

// Fragment is either a capability fragment or a fully composed device profile.
// It mirrors the subset of the EdgeX device profile schema the service uses.
type Fragment struct {
	Name            string     `yaml:"name"`
	Manufacturer    string     `yaml:"manufacturer,omitempty"`
	Model           string     `yaml:"model,omitempty"`
	Labels          []string   `yaml:"labels,omitempty"`
	Description     string     `yaml:"description,omitempty"`
	DeviceResources []Resource `yaml:"deviceResources"`
}

// Composition declares how one concrete profile is assembled from fragments.
type Composition struct {
	Name         string   `yaml:"name"`
	Output       string   `yaml:"output"`
	Model        string   `yaml:"model"`
	Capabilities []string `yaml:"capabilities"`
	Description  string   `yaml:"description"`
}

// Manifest lists every concrete profile the generator emits.
type Manifest struct {
	Compositions []Composition `yaml:"compositions"`
}

// LoadFragment parses one capability fragment file.
func LoadFragment(path string) (Fragment, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Fragment{}, fmt.Errorf("read fragment %s: %w", path, err)
	}
	var fragment Fragment
	if err := yaml.Unmarshal(raw, &fragment); err != nil {
		return Fragment{}, fmt.Errorf("parse fragment %s: %w", path, err)
	}
	return fragment, nil
}

// LoadManifest parses the composition manifest.
func LoadManifest(path string) (Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("read manifest %s: %w", path, err)
	}
	var manifest Manifest
	if err := yaml.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("parse manifest %s: %w", path, err)
	}
	return manifest, nil
}

// Merge composes a concrete profile following the capability order declared
// in the composition. Labels are unioned; resource ownership must be disjoint
// or the composition fails instead of silently overriding one fragment.
func Merge(composition Composition, fragments []Fragment) (Fragment, error) {
	byName := make(map[string]Fragment, len(fragments))
	for _, fragment := range fragments {
		byName[fragment.Name] = fragment
	}

	merged := Fragment{
		Name:         composition.Name,
		Manufacturer: "NereidAI",
		Model:        composition.Model,
		Description:  composition.Description,
	}
	seen := make(map[string]string)
	for _, capability := range composition.Capabilities {
		fragment, ok := byName[capability]
		if !ok {
			return Fragment{}, fmt.Errorf("composition %q references unknown capability %q",
				composition.Name, capability)
		}
		merged.Labels = appendUnique(merged.Labels, fragment.Labels...)
		for _, resource := range fragment.DeviceResources {
			if owner, conflict := seen[resource.Name]; conflict {
				return Fragment{}, fmt.Errorf("resource %q claimed by both %s and %s",
					resource.Name, owner, capability)
			}
			seen[resource.Name] = capability
			merged.DeviceResources = append(merged.DeviceResources, resource)
		}
	}
	return merged, nil
}

// ValidateFragment enforces the offline profile rules: non-empty names, value
// types from the neutral surface, valid directions, and unique resources.
func ValidateFragment(fragment Fragment) error {
	if fragment.Name == "" {
		return fmt.Errorf("fragment name is required")
	}
	seen := make(map[string]struct{}, len(fragment.DeviceResources))
	for _, resource := range fragment.DeviceResources {
		if resource.Name == "" {
			return fmt.Errorf("fragment %q contains a resource without a name", fragment.Name)
		}
		if _, dup := seen[resource.Name]; dup {
			return fmt.Errorf("fragment %q declares resource %q more than once", fragment.Name, resource.Name)
		}
		seen[resource.Name] = struct{}{}
		if _, ok := allowedValueTypes[resource.Properties.ValueType]; !ok {
			return fmt.Errorf("resource %q uses unsupported value type %q", resource.Name, resource.Properties.ValueType)
		}
		if _, ok := allowedDirections[resource.Properties.ReadWrite]; !ok {
			return fmt.Errorf("resource %q uses unsupported readWrite %q", resource.Name, resource.Properties.ReadWrite)
		}
	}
	return nil
}

// MarshalProfile renders a composed profile as canonical YAML with the
// project license header. Output is deterministic so checked-in files can be
// golden-tested against regeneration.
func MarshalProfile(profile Fragment) ([]byte, error) {
	if err := ValidateFragment(profile); err != nil {
		return nil, err
	}
	var body bytes.Buffer
	encoder := yaml.NewEncoder(&body)
	encoder.SetIndent(2)
	if err := encoder.Encode(profile); err != nil {
		return nil, fmt.Errorf("marshal profile %s: %w", profile.Name, err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("finalize profile %s: %w", profile.Name, err)
	}
	return append([]byte(spdxComment+generatedComment), body.Bytes()...), nil
}

func appendUnique(dst []string, values ...string) []string {
	existing := make(map[string]struct{}, len(dst))
	for _, value := range dst {
		existing[value] = struct{}{}
	}
	for _, value := range values {
		if _, ok := existing[value]; ok {
			continue
		}
		dst = append(dst, value)
	}
	return dst
}

// allowedValueTypes mirrors the neutral robot.ValueType* set, which matches
// EdgeX core-contracts value type names one-to-one.
var allowedValueTypes = map[string]struct{}{
	robot.ValueTypeString:  {},
	robot.ValueTypeBool:    {},
	robot.ValueTypeInt32:   {},
	robot.ValueTypeInt64:   {},
	robot.ValueTypeFloat64: {},
	robot.ValueTypeBinary:  {},
}

var allowedDirections = map[string]struct{}{
	"R":  {},
	"W":  {},
	"RW": {},
}
