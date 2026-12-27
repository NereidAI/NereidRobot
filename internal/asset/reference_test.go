// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package asset

import (
	"encoding/json"
	"strings"
	"testing"
)

const validReference = `{
  "asset_id": "9f3c2a14-6b7d-4e8a-9c21-5f0a8d7b6e43",
  "kind": "map",
  "storage_key": "maps/site-a/floor-1/lobby/v3/map.pgm",
  "content_type": "image/x-portable-graymap",
  "size_bytes": 1284506,
  "sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "staging_url": "http://robot-host:8501/stage/9f3c/map.pgm",
  "metadata": {"site": "site-a", "floor": "floor-1", "map": "lobby", "version": 3}
}`

const validSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseValidMapReference(t *testing.T) {
	t.Parallel()

	ref, err := Parse([]byte(validReference))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if ref.Kind != KindMap || ref.SizeBytes != 1284506 {
		t.Fatalf("unexpected reference: %+v", ref)
	}
	if ref.Metadata["site"] != "site-a" {
		t.Fatalf("metadata not preserved: %+v", ref.Metadata)
	}
}

func TestParseValidPhotoReference(t *testing.T) {
	t.Parallel()

	photo := strings.Replace(validReference, `"kind": "map"`, `"kind": "photo"`, 1)
	photo = strings.Replace(photo, "maps/site-a/floor-1/lobby/v3/map.pgm",
		"photos/site-a/mission-a/capture-a/v2/photo.jpg", 1)
	photo = strings.Replace(photo, "image/x-portable-graymap", "image/jpeg", 1)
	if _, err := Parse([]byte(photo)); err != nil {
		t.Fatalf("photo reference rejected: %v", err)
	}
}

func TestParsePreservesContentTypeParameters(t *testing.T) {
	t.Parallel()

	input := strings.Replace(validReference, "/v3/map.pgm", "/v3/map.yaml", 1)
	input = strings.Replace(input, "image/x-portable-graymap",
		"application/yaml; charset=utf-8", 1)
	ref, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if ref.ContentType != "application/yaml; charset=utf-8" {
		t.Fatalf("content type = %q", ref.ContentType)
	}
}

func TestParseAllowsMetadataOmission(t *testing.T) {
	t.Parallel()

	withoutMetadata := strings.Replace(validReference,
		`,
  "metadata": {"site": "site-a", "floor": "floor-1", "map": "lobby", "version": 3}`, "", 1)
	ref, err := Parse([]byte(withoutMetadata))
	if err != nil {
		t.Fatalf("metadata is optional: %v", err)
	}
	if ref.Metadata != nil {
		t.Fatalf("metadata = %+v, want nil", ref.Metadata)
	}
}

func TestParsePreservesLargeMetadataInteger(t *testing.T) {
	t.Parallel()

	const large = "9007199254740993"
	input := strings.Replace(validReference, `"version": 3`, `"captured_at_ns": `+large, 1)
	ref, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"captured_at_ns":`+large) {
		t.Fatalf("large metadata integer lost precision: %s", raw)
	}
}

func TestParseAcceptsAdditiveUnknownFields(t *testing.T) {
	t.Parallel()

	withExtra := strings.Replace(validReference, `"metadata"`,
		`"future_field": {"nested": true}, "metadata"`, 1)
	if _, err := Parse([]byte(withExtra)); err != nil {
		t.Fatalf("additive fields must be ignored: %v", err)
	}
}

func TestParseNormalizesUppercaseIdentifiers(t *testing.T) {
	t.Parallel()

	upperSHA := strings.ToUpper(validSHA)
	upperID := "9F3C2A14-6B7D-4E8A-9C21-5F0A8D7B6E43"
	input := strings.Replace(validReference, validSHA, upperSHA, 1)
	input = strings.Replace(input, "9f3c2a14-6b7d-4e8a-9c21-5f0a8d7b6e43", upperID, 1)
	ref, err := Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if ref.SHA256 != validSHA {
		t.Fatalf("sha not normalized: %s", ref.SHA256)
	}
	if ref.AssetID != strings.ToLower(upperID) {
		t.Fatalf("asset id not normalized: %s", ref.AssetID)
	}
}

func TestParseRejectsMalformedReferences(t *testing.T) {
	t.Parallel()

	cases := map[string]func(string) string{
		"not json": func(string) string { return "not-json" },
		"null document": func(string) string {
			return "null"
		},
		"trailing document": func(s string) string {
			return s + ` {"kind":"map"}`
		},
		"missing asset id": func(s string) string {
			return strings.Replace(s, `"asset_id": "9f3c2a14-6b7d-4e8a-9c21-5f0a8d7b6e43",`, "", 1)
		},
		"bad asset uuid": func(s string) string {
			return strings.Replace(s, "9f3c2a14-6b7d-4e8a-9c21-5f0a8d7b6e43", "not-a-uuid", 1)
		},
		"unknown kind": func(s string) string {
			return strings.Replace(s, `"kind": "map"`, `"kind": "video"`, 1)
		},
		"missing storage key": func(s string) string {
			return strings.Replace(s, `"storage_key": "maps/site-a/floor-1/lobby/v3/map.pgm",`, "", 1)
		},
		"bad sha": func(s string) string {
			return strings.Replace(s, validSHA, "deadbeef", 1)
		},
		"zero size": func(s string) string {
			return strings.Replace(s, `"size_bytes": 1284506`, `"size_bytes": 0`, 1)
		},
		"negative size": func(s string) string {
			return strings.Replace(s, `"size_bytes": 1284506`, `"size_bytes": -1`, 1)
		},
		"fractional size": func(s string) string {
			return strings.Replace(s, `"size_bytes": 1284506`, `"size_bytes": 1.5`, 1)
		},
		"bad content type": func(s string) string {
			return strings.Replace(s, "image/x-portable-graymap", "not-a-mime", 1)
		},
		"bad staging url": func(s string) string {
			return strings.Replace(s, "http://robot-host:8501/stage/9f3c/map.pgm",
				"file:///tmp/map.pgm", 1)
		},
		"relative staging url": func(s string) string {
			return strings.Replace(s, "http://robot-host:8501/stage/9f3c/map.pgm",
				"/stage/9f3c/map.pgm", 1)
		},
		"staging url with credentials": func(s string) string {
			return strings.Replace(s, "http://robot-host:8501",
				"http://user:secret@robot-host:8501", 1)
		},
		"path traversal": func(s string) string {
			return strings.Replace(s, "maps/site-a/floor-1/lobby/v3/map.pgm",
				"maps/site-a/../../etc/passwd", 1)
		},
		"absolute storage key": func(s string) string {
			return strings.Replace(s, "maps/site-a/floor-1/lobby/v3/map.pgm",
				"/maps/site-a/floor-1/lobby/v3/map.pgm", 1)
		},
		"wrong map root": func(s string) string {
			return strings.Replace(s, "maps/site-a/floor-1/lobby/v3/map.pgm",
				"photos/site-a/floor-1/lobby/v3/map.pgm", 1)
		},
		"missing map version": func(s string) string {
			return strings.Replace(s, "maps/site-a/floor-1/lobby/v3/map.pgm",
				"maps/site-a/floor-1/lobby/map.pgm", 1)
		},
		"non immutable map version": func(s string) string {
			return strings.Replace(s, "/v3/", "/v03/", 1)
		},
		"unsupported map artifact": func(s string) string {
			return strings.Replace(s, "map.pgm", "occupied-cells.bin", 1)
		},
		"metadata wrong type": func(s string) string {
			return strings.Replace(s,
				`"metadata": {"site": "site-a", "floor": "floor-1", "map": "lobby", "version": 3}`,
				`"metadata": ["site-a"]`, 1)
		},
		"null metadata": func(s string) string {
			return strings.Replace(s,
				`"metadata": {"site": "site-a", "floor": "floor-1", "map": "lobby", "version": 3}`,
				`"metadata": null`, 1)
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := Parse([]byte(mutate(validReference))); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestParseRejectsOversizedEvent(t *testing.T) {
	t.Parallel()

	huge := `{"asset_id":"9f3c2a14-6b7d-4e8a-9c21-5f0a8d7b6e43","kind":"map",` +
		`"storage_key":"maps/site-a/floor-1/lobby/v3/map.pgm",` +
		`"content_type":"image/x-portable-graymap","size_bytes":1,` +
		`"sha256":"` + validSHA + `",` +
		`"staging_url":"http://robot-host/map.pgm",` +
		`"metadata":{"site":"site-a","floor":"floor-1","map":"lobby","version":3},` +
		`"padding":"` + strings.Repeat("x", MaxReferenceBytes) + `"}`
	if _, err := Parse([]byte(huge)); err == nil ||
		!strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected too-large error, got %v", err)
	}
}

func TestMarshalRoundTripIsCompactJSON(t *testing.T) {
	t.Parallel()

	ref, err := Parse([]byte(validReference))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"asset_id":"9f3c2a14-6b7d-4e8a-9c21-5f0a8d7b6e43",` +
		`"kind":"map","storage_key":"maps/site-a/floor-1/lobby/v3/map.pgm",` +
		`"content_type":"image/x-portable-graymap","size_bytes":1284506,` +
		`"sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",` +
		`"staging_url":"http://robot-host:8501/stage/9f3c/map.pgm",` +
		`"metadata":{"floor":"floor-1","map":"lobby","site":"site-a","version":3}}`
	if string(raw) != want {
		t.Fatalf("canonical reference bytes differ:\n got %s\nwant %s", raw, want)
	}
	if _, err := Parse(raw); err != nil {
		t.Fatalf("round trip: %v", err)
	}
}
