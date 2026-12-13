// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package l0config proves that the L0 configuration-only onboarding demo is
// accepted without writing any connector code: the shipped YAML is checked
// offline against the generated device profiles and the real zenoh codec
// registry used at runtime.
package l0config

import (
	"path/filepath"
	"testing"

	"github.com/edgexfoundry/device-robot/internal/provisioning"
	"github.com/edgexfoundry/device-robot/internal/robot/zenoh"
)

func TestRobotXTemplateConforms(t *testing.T) {
	t.Parallel()

	repoRoot := filepath.Join("..", "..")
	index, err := provisioning.LoadProfileIndex(filepath.Join(repoRoot, "cmd", "res", "profiles"))
	if err != nil {
		t.Fatalf("load profile index: %v", err)
	}
	docs, err := provisioning.LoadDeviceDocuments(".")
	if err != nil {
		t.Fatalf("load demo device document: %v", err)
	}
	if len(docs) != 1 || len(docs[0].DeviceList) != 1 {
		t.Fatalf("expected exactly one demo device, got %+v", docs)
	}

	rules := provisioning.CodecRules{
		ReadCodec:  zenoh.KnownReadCodec,
		WriteCodec: zenoh.KnownWriteCodec,
		GoalCodec:  zenoh.KnownGoalCodec,
	}
	for _, device := range docs[0].DeviceList {
		if err := index.CheckDevice(device, rules); err != nil {
			t.Fatalf("L0 demo template failed conformance: %v", err)
		}
	}
}
