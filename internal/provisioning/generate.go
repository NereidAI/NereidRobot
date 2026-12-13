// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// manifestFileName is excluded from fragment discovery.
const manifestFileName = "compositions.yaml"

// LoadAllFragments reads every capability fragment in a directory, excluding
// the composition manifest. Fragments are returned sorted by file name for
// deterministic merge input.
func LoadAllFragments(dir string) ([]Fragment, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read fragment directory %s: %w", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" || entry.Name() == manifestFileName {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	fragments := make([]Fragment, 0, len(names))
	for _, name := range names {
		fragment, err := LoadFragment(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if err := ValidateFragment(fragment); err != nil {
			return nil, fmt.Errorf("fragment %s: %w", name, err)
		}
		fragments = append(fragments, fragment)
	}
	return fragments, nil
}

// Generate resolves every manifest composition against the fragments and
// writes one canonical profile per composition into outputDir. It returns the
// written output file names in manifest order.
func Generate(manifest Manifest, fragments []Fragment, outputDir string) ([]string, error) {
	written := make([]string, 0, len(manifest.Compositions))
	for _, composition := range manifest.Compositions {
		merged, err := Merge(composition, fragments)
		if err != nil {
			return nil, err
		}
		rendered, err := MarshalProfile(merged)
		if err != nil {
			return nil, err
		}
		target := filepath.Join(outputDir, composition.Output)
		if err := os.WriteFile(target, rendered, 0o600); err != nil {
			return nil, fmt.Errorf("write profile %s: %w", target, err)
		}
		written = append(written, target)
	}
	return written, nil
}
