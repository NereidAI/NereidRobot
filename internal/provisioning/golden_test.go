// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGeneratedProfilesInSync regenerates every composition in memory and
// compares the result byte-for-byte with the checked-in profile, so a
// fragment change cannot ship without regenerating outputs (make profiles).
func TestGeneratedProfilesInSync(t *testing.T) {
	t.Parallel()

	manifest, err := LoadManifest(profilesRepoDir("capabilities", "compositions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	fragments, err := LoadAllFragments(profilesRepoDir("capabilities"))
	if err != nil {
		t.Fatal(err)
	}

	for _, composition := range manifest.Compositions {
		t.Run(composition.Name, func(t *testing.T) {
			t.Parallel()

			merged, err := Merge(composition, fragments)
			if err != nil {
				t.Fatalf("merge: %v", err)
			}
			want, err := MarshalProfile(merged)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			got, err := os.ReadFile(profilesRepoDir(composition.Output))
			if err != nil {
				t.Fatalf("checked-in profile missing; run make profiles: %v", err)
			}
			if string(got) != string(want) {
				t.Fatalf("%s is out of sync with its fragments; run make profiles", composition.Output)
			}
		})
	}
}

// TestEveryCompositionHasUniqueOutput guards against two compositions
// overwriting the same generated file.
func TestEveryCompositionHasUniqueOutput(t *testing.T) {
	t.Parallel()

	manifest, err := LoadManifest(profilesRepoDir("capabilities", "compositions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, composition := range manifest.Compositions {
		if owner, dup := seen[composition.Output]; dup {
			t.Fatalf("output %s claimed by both %s and %s", composition.Output, owner, composition.Name)
		}
		seen[composition.Output] = composition.Name
		if filepath.Ext(composition.Output) != ".yaml" {
			t.Fatalf("composition %s output must be a .yaml file", composition.Name)
		}
	}
}
