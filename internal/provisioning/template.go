// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/edgexfoundry/device-robot/internal/robot"
	"gopkg.in/yaml.v3"
)

// CodecRules injects the transport-specific codec registries so this package
// stays transport-neutral. The zenoh connector's exported Known*Codec
// functions are the production wiring.
type CodecRules struct {
	ReadCodec  func(name string) bool
	WriteCodec func(name string) bool
	GoalCodec  func(name string) bool
}

// MappingEntry is one Subscriptions or Writes row in a device template.
type MappingEntry struct {
	Topic    string `yaml:"Topic"`
	Resource string `yaml:"Resource"`
	Type     string `yaml:"Type"`
}

// ActionEntry is one Actions row in a device template.
type ActionEntry struct {
	Action     string `yaml:"Action"`
	SendGoal   string `yaml:"SendGoal"`
	GetResult  string `yaml:"GetResult"`
	CancelGoal string `yaml:"CancelGoal"`
	Feedback   string `yaml:"Feedback"`
	GoalCodec  string `yaml:"GoalCodec"`
}

// ProtocolTemplate is the Robot protocol-properties block under validation.
// Only fields relevant to offline conformance are decoded.
type ProtocolTemplate struct {
	Kind          string         `yaml:"Kind"`
	Subscriptions []MappingEntry `yaml:"Subscriptions"`
	Writes        []MappingEntry `yaml:"Writes"`
	Actions       []ActionEntry  `yaml:"Actions"`
}

// DeviceTemplate mirrors one deviceList entry.
type DeviceTemplate struct {
	Name        string                      `yaml:"name"`
	ProfileName string                      `yaml:"profileName"`
	Protocols   map[string]ProtocolTemplate `yaml:"protocols"`
}

// DeviceDocument is the top-level provisioning document.
type DeviceDocument struct {
	DeviceList []DeviceTemplate `yaml:"deviceList"`
}

// ProfileIndex resolves profile names to validated fragments for conformance
// checks.
type ProfileIndex map[string]Fragment

// LoadProfileIndex loads every generated *.yaml profile in a directory
// (non-recursive, matching the EdgeX SDK loader) and validates each one.
func LoadProfileIndex(dir string) (ProfileIndex, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read profile directory %s: %w", dir, err)
	}
	index := make(ProfileIndex)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		profile, err := LoadFragment(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		if err := ValidateFragment(profile); err != nil {
			return nil, fmt.Errorf("profile %s: %w", entry.Name(), err)
		}
		index[profile.Name] = profile
	}
	return index, nil
}

// LoadDeviceDocuments reads provisioning templates, including disabled
// *.yaml.example files, so the shipped templates stay covered before an
// operator enables them.
func LoadDeviceDocuments(dir string) ([]DeviceDocument, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read device directory %s: %w", dir, err)
	}
	var docs []DeviceDocument
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || (!strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml") &&
			!strings.HasSuffix(name, ".yaml.example") && !strings.HasSuffix(name, ".yml.example")) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		var doc DeviceDocument
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("parse device template %s: %w", name, err)
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

// CheckDevice validates one provisioned device against the profile index and
// the transport codec rules. Mock devices carry no mappings and only need a
// known profile; zenoh devices are checked row by row.
func (index ProfileIndex) CheckDevice(device DeviceTemplate, rules CodecRules) error {
	profile, ok := index[device.ProfileName]
	if !ok {
		return fmt.Errorf("device %q references unknown profile %q", device.Name, device.ProfileName)
	}
	protocol, ok := device.Protocols["Robot"]
	if !ok {
		return fmt.Errorf("device %q has no Robot protocol block", device.Name)
	}
	switch protocol.Kind {
	case robot.KindMock, "":
		return nil
	case robot.KindZenoh:
	default:
		return fmt.Errorf("device %q uses unknown connector kind %q", device.Name, protocol.Kind)
	}

	resources := make(map[string]Resource, len(profile.DeviceResources))
	for _, resource := range profile.DeviceResources {
		resources[resource.Name] = resource
	}
	if err := checkMappings(device.Name, "Subscriptions", protocol.Subscriptions, resources, rules.ReadCodec, true); err != nil {
		return err
	}
	if err := checkMappings(device.Name, "Writes", protocol.Writes, resources, rules.WriteCodec, false); err != nil {
		return err
	}
	return checkActions(device.Name, protocol.Actions, rules.GoalCodec)
}

func checkMappings(deviceName, block string, entries []MappingEntry, resources map[string]Resource,
	codecKnown func(string) bool, forRead bool) error {
	seen := make(map[string]struct{}, len(entries))
	for i, entry := range entries {
		if strings.TrimSpace(entry.Topic) == "" || strings.TrimSpace(entry.Resource) == "" || strings.TrimSpace(entry.Type) == "" {
			return fmt.Errorf("device %q %s[%d]: Topic, Resource, and Type are all required", deviceName, block, i)
		}
		if _, dup := seen[entry.Resource]; dup {
			return fmt.Errorf("device %q %s: resource %q is mapped more than once", deviceName, block, entry.Resource)
		}
		seen[entry.Resource] = struct{}{}
		resource, ok := resources[entry.Resource]
		if !ok {
			return fmt.Errorf("device %q %s[%d]: resource %q is not declared in the device profile", deviceName, block, i, entry.Resource)
		}
		if forRead && !allowsRead(resource.Properties.ReadWrite) {
			return fmt.Errorf("device %q %s[%d]: resource %q is not readable", deviceName, block, i, entry.Resource)
		}
		if !forRead && !allowsWrite(resource.Properties.ReadWrite) {
			return fmt.Errorf("device %q %s[%d]: resource %q is not writable", deviceName, block, i, entry.Resource)
		}
		if !codecKnown(entry.Type) {
			return fmt.Errorf("device %q %s[%d]: unknown codec %q", deviceName, block, i, entry.Type)
		}
	}
	return nil
}

func checkActions(deviceName string, entries []ActionEntry, goalCodecKnown func(string) bool) error {
	seen := make(map[string]struct{}, len(entries))
	for i, entry := range entries {
		if entry.Action == "" || entry.SendGoal == "" || entry.GetResult == "" || entry.CancelGoal == "" || entry.GoalCodec == "" {
			return fmt.Errorf("device %q Actions[%d]: Action, SendGoal, GetResult, CancelGoal, and GoalCodec are all required",
				deviceName, i)
		}
		if _, dup := seen[entry.Action]; dup {
			return fmt.Errorf("device %q Actions: action %q is mapped more than once", deviceName, entry.Action)
		}
		seen[entry.Action] = struct{}{}
		if !goalCodecKnown(entry.GoalCodec) {
			return fmt.Errorf("device %q Actions[%d]: unknown goal codec %q", deviceName, i, entry.GoalCodec)
		}
	}
	return nil
}

func allowsRead(direction string) bool {
	return direction == "R" || direction == "RW"
}

func allowsWrite(direction string) bool {
	return direction == "W" || direction == "RW"
}
