// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunOnShippedAssets runs the onboarding gate against the real generated
// profiles and vendor templates, so a broken shipped template fails the
// normal network-free test run.
func TestRunOnShippedAssets(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	if err := run(&out, "../../cmd/res/profiles", "../../cmd/res/devices"); err != nil {
		t.Fatalf("shipped assets must pass conformance: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "passed") {
		t.Fatalf("missing summary line in output:\n%s", out.String())
	}
}

const testProfile = `
name: conformance.test.profile
deviceResources:
  - name: Battery
    description: test battery resource
    properties:
      valueType: Int32
      readWrite: R
`

func writeDir(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestRunRejectsUnknownCodec(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	profilesDir := filepath.Join(root, "profiles")
	devicesDir := filepath.Join(root, "devices")
	if err := os.MkdirAll(profilesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(devicesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeDir(t, profilesDir, "test.yaml", testProfile)

	device := `
deviceList:
  - name: bad-bot
    profileName: conformance.test.profile
    protocols:
      Robot:
        Kind: zenoh
        Endpoint: tcp/127.0.0.1:7447
        Subscriptions:
          - Topic: battery
            Resource: Battery
            Type: not-a-real-codec
`
	writeDir(t, devicesDir, "bad.yaml", device)

	var out bytes.Buffer
	err := run(&out, profilesDir, devicesDir)
	if err == nil {
		t.Fatal("conformance passed for an unknown codec")
	}
	if !strings.Contains(err.Error(), "bad-bot") || !strings.Contains(err.Error(), "not-a-real-codec") {
		t.Fatalf("error must name the device and codec, got: %v", err)
	}
}

func TestRunAcceptsValidTemplate(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	profilesDir := filepath.Join(root, "profiles")
	devicesDir := filepath.Join(root, "devices")
	if err := os.MkdirAll(profilesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(devicesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeDir(t, profilesDir, "test.yaml", testProfile)

	device := `
deviceList:
  - name: good-bot
    profileName: conformance.test.profile
    protocols:
      Robot:
        Kind: zenoh
        Endpoint: tcp/127.0.0.1:7447
        Subscriptions:
          - Topic: battery
            Resource: Battery
            Type: uint8
`
	writeDir(t, devicesDir, "good.yaml", device)

	var out bytes.Buffer
	if err := run(&out, profilesDir, devicesDir); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
	if !strings.Contains(out.String(), "OK good-bot") {
		t.Fatalf("missing OK line for good-bot:\n%s", out.String())
	}
}

func TestRunFailsOnEmptyDeviceDirectory(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	profilesDir := filepath.Join(root, "profiles")
	devicesDir := filepath.Join(root, "devices")
	if err := os.MkdirAll(profilesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(devicesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeDir(t, profilesDir, "test.yaml", testProfile)

	var out bytes.Buffer
	if err := run(&out, profilesDir, devicesDir); err == nil {
		t.Fatal("conformance passed for a directory with no device templates")
	}
}
