// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"

	"github.com/edgexfoundry/device-robot/internal/asset"
)

const testMapReference = `{"asset_id":"9f3c2a14-6b7d-4e8a-9c21-5f0a8d7b6e43",` +
	`"kind":"map","storage_key":"maps/site-a/floor-1/lobby/v3/map.pgm",` +
	`"content_type":"image/x-portable-graymap","size_bytes":1284506,` +
	`"sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",` +
	`"staging_url":"http://robot-host:8501/stage/map.pgm",` +
	`"metadata":{"site":"site-a"}}`

func TestDecodeAssetReference(t *testing.T) {
	t.Parallel()

	value, err := decodeAssetReference(encodeCDRString(testMapReference))
	if err != nil {
		t.Fatalf("decodeAssetReference: %v", err)
	}
	text, ok := value.(string)
	if !ok {
		t.Fatalf("value type %T, want string", value)
	}
	if strings.ContainsAny(text, "\n\t") {
		t.Fatalf("decoded event is not compact: %q", text)
	}
	var ref asset.Reference
	if err := json.Unmarshal([]byte(text), &ref); err != nil {
		t.Fatalf("decoded event is not JSON: %v", err)
	}
	if ref.StorageKey != "maps/site-a/floor-1/lobby/v3/map.pgm" {
		t.Fatalf("unexpected storage key: %s", ref.StorageKey)
	}
}

func TestDecodeAssetReferenceRejectsInvalidEvent(t *testing.T) {
	t.Parallel()

	_, err := decodeAssetReference(encodeCDRString(`{"kind":"map"}`))
	if err == nil || !strings.Contains(err.Error(), "asset_id") {
		t.Fatalf("expected asset_id validation error, got %v", err)
	}
}

func TestDecodeAssetReferenceBoundsCDRStringLength(t *testing.T) {
	t.Parallel()

	// Only the encapsulation and an impossibly large string length are
	// present. Decoding must reject the limit before checking for the absent
	// payload or allocating based on the length.
	payload := append([]byte(nil), cdrLEHeader[:]...)
	payload = binary.LittleEndian.AppendUint32(payload, 0xffffffff)
	_, err := decodeAssetReference(payload)
	if err == nil || !strings.Contains(err.Error(), "exceeds limit") {
		t.Fatalf("expected string-length limit error, got %v", err)
	}
}

func TestAssetReferenceCodecRegistration(t *testing.T) {
	t.Parallel()

	entry, ok := readCodecs()[codecAssetReference]
	if !ok {
		t.Fatalf("codec %s is not registered", codecAssetReference)
	}
	if entry.valueType != "String" {
		t.Fatalf("value type = %s, want String", entry.valueType)
	}
	if !KnownReadCodec(codecAssetReference) {
		t.Fatal("KnownReadCodec rejected the asset reference codec")
	}
}
