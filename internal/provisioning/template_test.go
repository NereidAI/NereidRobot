// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/edgexfoundry/device-robot/internal/robot"
	"github.com/edgexfoundry/device-robot/internal/robot/zenoh"
)

// zenohCodecRules binds the conformance checker to the real codec registry,
// so template validation and runtime parsing cannot drift apart.
func zenohCodecRules() CodecRules {
	return CodecRules{
		ReadCodec:  zenoh.KnownReadCodec,
		WriteCodec: zenoh.KnownWriteCodec,
		GoalCodec:  zenoh.KnownGoalCodec,
	}
}

func TestShippedDeviceTemplatesConform(t *testing.T) {
	t.Parallel()

	index, err := LoadProfileIndex(profilesRepoDir())
	if err != nil {
		t.Fatalf("LoadProfileIndex: %v", err)
	}
	docs, err := LoadDeviceDocuments(profilesRepoDir("..", "devices"))
	if err != nil {
		t.Fatalf("LoadDeviceDocuments: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("no device templates found under cmd/res/devices")
	}
	rules := zenohCodecRules()
	for _, doc := range docs {
		for _, device := range doc.DeviceList {
			t.Run(device.Name, func(t *testing.T) {
				t.Parallel()
				if err := index.CheckDevice(device, rules); err != nil {
					t.Fatalf("conformance: %v", err)
				}
			})
		}
	}
}

func TestCheckDeviceRejects(t *testing.T) {
	t.Parallel()

	index := ProfileIndex{
		"nereid-robot-telemetry": Fragment{
			Name: "nereid-robot-telemetry",
			DeviceResources: []Resource{
				{Name: "Charging", Properties: ResourceProperties{ValueType: "Bool", ReadWrite: "R"}},
				{Name: "Command", Properties: ResourceProperties{ValueType: "String", ReadWrite: "W"}},
			},
		},
	}
	rules := zenohCodecRules()
	zenohProtocol := func() map[string]ProtocolTemplate {
		return map[string]ProtocolTemplate{
			"Robot": {
				Kind: robot.KindZenoh,
				Subscriptions: []MappingEntry{
					{Topic: "flag", Resource: "Charging", Type: "bool"},
				},
				Writes: []MappingEntry{
					{Topic: "cmd", Resource: "Command", Type: "twist"},
				},
			},
		}
	}

	cases := map[string]DeviceTemplate{
		"unknown profile": {
			Name: "d1", ProfileName: "nereid-robot-missing",
			Protocols: zenohProtocol(),
		},
		"subscription resource missing": {
			Name: "d2", ProfileName: "nereid-robot-telemetry",
			Protocols: map[string]ProtocolTemplate{
				"Robot": {Kind: robot.KindZenoh, Subscriptions: []MappingEntry{
					{Topic: "x", Resource: "Ghost", Type: "bool"},
				}},
			},
		},
		"write-only resource used as subscription": {
			Name: "d3", ProfileName: "nereid-robot-telemetry",
			Protocols: map[string]ProtocolTemplate{
				"Robot": {Kind: robot.KindZenoh, Subscriptions: []MappingEntry{
					{Topic: "x", Resource: "Command", Type: "string"},
				}},
			},
		},
		"unknown read codec": {
			Name: "d4", ProfileName: "nereid-robot-telemetry",
			Protocols: map[string]ProtocolTemplate{
				"Robot": {Kind: robot.KindZenoh, Subscriptions: []MappingEntry{
					{Topic: "x", Resource: "Charging", Type: "avro"},
				}},
			},
		},
		"unknown write codec": {
			Name: "d5", ProfileName: "nereid-robot-telemetry",
			Protocols: map[string]ProtocolTemplate{
				"Robot": {Kind: robot.KindZenoh, Writes: []MappingEntry{
					{Topic: "x", Resource: "Command", Type: "grpc"},
				}},
			},
		},
		"missing topic": {
			Name: "d6", ProfileName: "nereid-robot-telemetry",
			Protocols: map[string]ProtocolTemplate{
				"Robot": {Kind: robot.KindZenoh, Subscriptions: []MappingEntry{
					{Topic: "", Resource: "Charging", Type: "bool"},
				}},
			},
		},
		"unknown connector kind": {
			Name: "d7", ProfileName: "nereid-robot-telemetry",
			Protocols: map[string]ProtocolTemplate{
				"Robot": {Kind: "websocket"},
			},
		},
		"unknown goal codec": {
			Name: "d8", ProfileName: "nereid-robot-telemetry",
			Protocols: map[string]ProtocolTemplate{
				"Robot": {Kind: robot.KindZenoh, Actions: []ActionEntry{
					{Action: "a", SendGoal: "a/sg", GetResult: "a/gr", CancelGoal: "a/cg", GoalCodec: "thrift"},
				}},
			},
		},
		"action missing send goal key": {
			Name: "d9", ProfileName: "nereid-robot-telemetry",
			Protocols: map[string]ProtocolTemplate{
				"Robot": {Kind: robot.KindZenoh, Actions: []ActionEntry{
					{Action: "a", GetResult: "a/gr", CancelGoal: "a/cg", GoalCodec: "raw-cdr"},
				}},
			},
		},
	}
	for name, device := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := index.CheckDevice(device, rules); err == nil {
				t.Fatalf("%s must be rejected", name)
			}
		})
	}
}

func TestLoadDeviceDocumentsAcceptsExampleSuffix(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	doc := `
deviceList:
  - name: sample
    profileName: nereid-robot-base
    protocols:
      Robot:
        Kind: mock
`
	if err := os.WriteFile(filepath.Join(dir, "sample.yaml.example"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	docs, err := LoadDeviceDocuments(dir)
	if err != nil {
		t.Fatalf("LoadDeviceDocuments: %v", err)
	}
	if len(docs) != 1 || docs[0].DeviceList[0].Name != "sample" {
		t.Fatalf("parsed docs = %+v", docs)
	}
}
