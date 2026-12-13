// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Command profilegen composes concrete EdgeX device profiles from the
// capability fragments under cmd/res/profiles/capabilities according to the
// composition manifest. It is a build-time tool: run `make profiles` after
// changing a fragment or the manifest, and commit the regenerated outputs.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/edgexfoundry/device-robot/internal/provisioning"
)

func main() {
	profilesDir := flag.String("profiles", "cmd/res/profiles", "directory containing the capabilities fragment directory and generated profiles")
	flag.Parse()

	fragmentDir := filepath.Join(*profilesDir, "capabilities")
	manifest, err := provisioning.LoadManifest(filepath.Join(fragmentDir, "compositions.yaml"))
	if err != nil {
		fatal(err)
	}
	fragments, err := provisioning.LoadAllFragments(fragmentDir)
	if err != nil {
		fatal(err)
	}
	written, err := provisioning.Generate(manifest, fragments, *profilesDir)
	if err != nil {
		fatal(err)
	}
	for _, path := range written {
		fmt.Println("generated", path)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "profilegen:", err)
	os.Exit(1)
}
