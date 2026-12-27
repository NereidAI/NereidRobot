// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package artifact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validManifest() Manifest {
	return Manifest{
		ArtifactVersion: Version,
		ArtifactID:      "9f3c2a14-6b7d-4e8a-9c21-5f0a8d7b6e43",
		TenantID:        "tenant-a",
		DeviceID:        "wheeltec-bot1",
		EdgeID:          "edge-1",
		Correlation: Correlation{
			SessionID: "session-1",
			MissionID: "mission-1",
			JobID:     "job-1",
		},
		MissionID:      "mission-1",
		JobID:          "job-1",
		StepID:         "s2",
		Kind:           KindImage,
		ContentType:    "image/jpeg",
		SizeBytes:      12345,
		SHA256:         testSHA,
		CreatedAt:      "2026-12-27T10:02:00+08:00",
		RetentionClass: RetentionStandard,
		Storage: Storage{
			Provider: StorageLocalSpool,
			Key:      "photos/site-a/mission-1/capture-1/v1/photo.jpg",
			Status:   StorageStatusStaged,
		},
	}
}

func TestManifestRoundTripAndEmptyChunks(t *testing.T) {
	t.Parallel()

	manifest := validManifest()
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"received_chunks":[]`) {
		t.Fatalf("received_chunks must serialize as []: %s", raw)
	}
	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if parsed.ArtifactID != manifest.ArtifactID || len(parsed.Upload.ReceivedChunks) != 0 {
		t.Fatalf("parsed = %+v", parsed)
	}
}

func TestManifestRejectsMalformed(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*Manifest){
		"bad version":       func(m *Manifest) { m.ArtifactVersion = "nereid.artifact/v2" },
		"missing id":        func(m *Manifest) { m.ArtifactID = "" },
		"missing device":    func(m *Manifest) { m.DeviceID = "" },
		"bad kind":          func(m *Manifest) { m.Kind = "photo" },
		"bad content type":  func(m *Manifest) { m.ContentType = "jpg" },
		"zero size":         func(m *Manifest) { m.SizeBytes = 0 },
		"bad sha":           func(m *Manifest) { m.SHA256 = "deadbeef" },
		"bad timestamp":     func(m *Manifest) { m.CreatedAt = "today" },
		"bad retention":     func(m *Manifest) { m.RetentionClass = "forever" },
		"missing provider":  func(m *Manifest) { m.Storage.Provider = "" },
		"missing status":    func(m *Manifest) { m.Storage.Status = "" },
		"negative chunk":    func(m *Manifest) { m.Upload.ChunkSize = -1 },
		"nil received list": func(m *Manifest) { m.Upload.ReceivedChunks = nil },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			manifest := validManifest()
			mutate(&manifest)
			if name == "nil received list" {
				if err := manifest.Validate(); err != nil {
					t.Fatalf("nil received list should normalize to empty: %v", err)
				}
				if manifest.Upload.ReceivedChunks == nil {
					t.Fatal("Validate did not normalize nil received_chunks")
				}
				return
			}
			if err := manifest.Validate(); err == nil {
				t.Fatalf("%s accepted", name)
			}
		})
	}
	if _, err := Parse([]byte(validManifestJSONWithExtra())); err == nil {
		t.Fatal("unknown manifest field must be rejected")
	}
	if _, err := Parse([]byte(`{} {}`)); err == nil {
		t.Fatal("trailing manifest value must be rejected")
	}
}

func validManifestJSONWithExtra() string {
	raw, _ := json.Marshal(validManifest())
	return strings.TrimSuffix(string(raw), "}") + `,"unexpected":true}`
}

func TestWriteFileAndUUID(t *testing.T) {
	t.Parallel()

	id, err := NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 36 || id[14] != '4' {
		t.Fatalf("UUID = %q", id)
	}
	path := filepath.Join(t.TempDir(), "manifests", "m.json")
	manifest := validManifest()
	if err := WriteFile(path, manifest); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(raw); err != nil {
		t.Fatalf("written manifest: %v", err)
	}
}
