// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"path/filepath"
	"testing"
)

// profilesRepoDir resolves the shipped profiles directory from the package
// test working directory (go test runs with the package directory as cwd).
func profilesRepoDir(parts ...string) string {
	root := []string{"..", "..", "cmd", "res", "profiles"}
	return filepath.Join(append(root, parts...)...)
}

func TestLoadCapabilityFragments(t *testing.T) {
	t.Parallel()

	base, err := LoadFragment(profilesRepoDir("capabilities", "robot-base.yaml"))
	if err != nil {
		t.Fatalf("LoadFragment base: %v", err)
	}
	if base.Name != "robot-base" {
		t.Fatalf("fragment name = %q", base.Name)
	}
	wantBase := []string{
		"Connected", "BatteryPercent", "State", "Charging",
		"StatusWord", "OperatingMode", "PowerVoltage", "EmergencyStop", "StatusPose",
	}
	assertResourceSet(t, base, wantBase)

	nav, err := LoadFragment(profilesRepoDir("capabilities", "robot-nav.yaml"))
	if err != nil {
		t.Fatalf("LoadFragment nav: %v", err)
	}
	wantNav := []string{"PoseJSON", "Command", "LastCommand", "Goal", "GoalQuery", "GoalCancel", "GoalStatus", "LocomotionVelocity", "LocomotionStop", "NavigationStatus", "NavigationCancel"}
	assertResourceSet(t, nav, wantNav)

	if err := ValidateFragment(base); err != nil {
		t.Fatalf("base fragment invalid: %v", err)
	}
	if err := ValidateFragment(nav); err != nil {
		t.Fatalf("nav fragment invalid: %v", err)
	}
}

func TestMergeCapabilities(t *testing.T) {
	t.Parallel()

	base := mustFragment(t, "robot-base.yaml")
	nav := mustFragment(t, "robot-nav.yaml")

	merged, err := Merge(Composition{
		Name:         "nereid-robot-telemetry",
		Capabilities: []string{"robot-base", "robot-nav"},
		Description:  "merged",
	}, []Fragment{base, nav})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if merged.Name != "nereid-robot-telemetry" {
		t.Fatalf("merged name = %q", merged.Name)
	}
	if len(merged.DeviceResources) != len(base.DeviceResources)+len(nav.DeviceResources) {
		t.Fatalf("merged resource count = %d, want %d",
			len(merged.DeviceResources), len(base.DeviceResources)+len(nav.DeviceResources))
	}
	if err := ValidateFragment(merged); err != nil {
		t.Fatalf("merged profile invalid: %v", err)
	}

	// A resource claimed by two fragments is an ownership conflict, never a
	// silent override.
	dup := Fragment{
		Name: "robot-dup",
		DeviceResources: []Resource{
			{Name: "Connected", Properties: ResourceProperties{ValueType: "Bool", ReadWrite: "R"}},
		},
	}
	if _, err := Merge(Composition{Name: "bad", Capabilities: []string{"robot-base", "robot-dup"}},
		[]Fragment{base, dup}); err == nil {
		t.Fatal("duplicate resource across fragments must be rejected")
	}
}

func TestMergeRejectsUnknownCapability(t *testing.T) {
	t.Parallel()

	base := mustFragment(t, "robot-base.yaml")
	if _, err := Merge(Composition{
		Name:         "nereid-robot-x",
		Capabilities: []string{"robot-base", "robot-missing"},
	}, []Fragment{base}); err == nil {
		t.Fatal("unknown capability in a composition must be rejected")
	}
}

func TestValidateFragmentRejectsBadResources(t *testing.T) {
	t.Parallel()

	cases := map[string]Fragment{
		"empty name": {DeviceResources: []Resource{
			{Properties: ResourceProperties{ValueType: "String", ReadWrite: "R"}},
		}},
		"unknown value type": {DeviceResources: []Resource{
			{Name: "Weird", Properties: ResourceProperties{ValueType: "Decimal256", ReadWrite: "R"}},
		}},
		"bad direction": {DeviceResources: []Resource{
			{Name: "Weird", Properties: ResourceProperties{ValueType: "String", ReadWrite: "X"}},
		}},
		"duplicate resource": {DeviceResources: []Resource{
			{Name: "Twice", Properties: ResourceProperties{ValueType: "Bool", ReadWrite: "R"}},
			{Name: "Twice", Properties: ResourceProperties{ValueType: "Bool", ReadWrite: "R"}},
		}},
	}
	for name, fragment := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fragment.Name = "robot-bad"
			if err := ValidateFragment(fragment); err == nil {
				t.Fatalf("%s must be rejected", name)
			}
		})
	}
}

func TestLoadManifest(t *testing.T) {
	t.Parallel()

	manifest, err := LoadManifest(profilesRepoDir("capabilities", "compositions.yaml"))
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if len(manifest.Compositions) < 2 {
		t.Fatalf("compositions = %d, want at least base and telemetry", len(manifest.Compositions))
	}
	names := map[string]Composition{}
	for _, composition := range manifest.Compositions {
		names[composition.Name] = composition
	}
	if _, ok := names["nereid-robot-base"]; !ok {
		t.Fatal("manifest must define nereid-robot-base")
	}
	if _, ok := names["nereid-robot-telemetry"]; !ok {
		t.Fatal("manifest must define nereid-robot-telemetry")
	}
}

func mustFragment(t *testing.T, file string) Fragment {
	t.Helper()
	fragment, err := LoadFragment(profilesRepoDir("capabilities", file))
	if err != nil {
		t.Fatalf("LoadFragment %s: %v", file, err)
	}
	return fragment
}

func assertResourceSet(t *testing.T, fragment Fragment, want []string) {
	t.Helper()
	if len(fragment.DeviceResources) != len(want) {
		t.Fatalf("%s resources = %d, want %d", fragment.Name, len(fragment.DeviceResources), len(want))
	}
	got := make(map[string]Resource, len(fragment.DeviceResources))
	for _, resource := range fragment.DeviceResources {
		got[resource.Name] = resource
	}
	for _, name := range want {
		if _, ok := got[name]; !ok {
			t.Fatalf("%s missing resource %q; have %v", fragment.Name, name, keys(got))
		}
	}
}

func keys(m map[string]Resource) []string {
	out := make([]string, 0, len(m))
	for name := range m {
		out = append(out, name)
	}
	return out
}
