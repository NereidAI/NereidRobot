// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Command conformance is the offline onboarding gate (WP-13). It validates
// every vendor device template in a directory against the generated device
// profiles and the transport codec registries, without contacting a broker,
// bridge, robot, or EdgeX core. Exit status is zero only when every device
// passes; each failure is reported so one run lists all gate violations.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/edgexfoundry/device-robot/internal/provisioning"
	"github.com/edgexfoundry/device-robot/internal/robot/zenoh"
)

func main() {
	profilesDir := flag.String("profiles", "cmd/res/profiles", "directory containing generated device profiles")
	devicesDir := flag.String("devices", "cmd/res/devices", "directory containing vendor device templates")
	flag.Parse()

	if err := run(os.Stdout, *profilesDir, *devicesDir); err != nil {
		fmt.Fprintln(os.Stderr, "conformance:", err)
		os.Exit(1)
	}
}

// run loads the profile index and every device document, then checks each
// device against the zenoh codec registries. All devices are evaluated so a
// single run reports every violation; the returned error lists the failures.
func run(w io.Writer, profilesDir, devicesDir string) error {
	index, err := provisioning.LoadProfileIndex(profilesDir)
	if err != nil {
		return err
	}
	docs, err := provisioning.LoadDeviceDocuments(devicesDir)
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return fmt.Errorf("no device templates found in %s", devicesDir)
	}

	rules := provisioning.CodecRules{
		ReadCodec:  zenoh.KnownReadCodec,
		WriteCodec: zenoh.KnownWriteCodec,
		GoalCodec:  zenoh.KnownGoalCodec,
	}

	var failures []string
	checked := 0
	for _, doc := range docs {
		for _, device := range doc.DeviceList {
			checked++
			if err := index.CheckDevice(device, rules); err != nil {
				failures = append(failures, err.Error())
				continue
			}
			fmt.Fprintf(w, "OK %s (profile %s)\n", device.Name, device.ProfileName)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%d of %d device(s) failed conformance:\n- %s",
			len(failures), checked, strings.Join(failures, "\n- "))
	}
	fmt.Fprintf(w, "conformance: %d device(s) passed\n", checked)
	return nil
}
