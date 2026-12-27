// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package asset validates the small reference events that stand in for map,
// photo, and point-cloud bytes on the device readings path. It deliberately
// knows nothing about object storage, transfer protocols, or robot vendors.
package asset

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	// KindMap identifies a grid or point-cloud map artifact.
	KindMap = "map"
	// KindPhoto identifies one captured image.
	KindPhoto = "photo"
	// KindPointCloud identifies a standalone point-cloud artifact.
	KindPointCloud = "pointcloud"

	// MaxReferenceBytes bounds the JSON event. Asset bytes never enter this
	// path, so a reference larger than this is malformed rather than a reason
	// to grow the service's reading buffers.
	MaxReferenceBytes = 16 << 10
)

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	shaPattern  = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	slugPattern = `[a-z0-9]+(?:-[a-z0-9]+)*`

	mapKeyPattern = regexp.MustCompile(`^maps/(` + slugPattern + `)/(` + slugPattern + `)/(` + slugPattern +
		`)/v([1-9][0-9]*)/(map\.(?:pgm|yaml|pcd))$`)
	photoKeyPattern = regexp.MustCompile(`^photos/(` + slugPattern + `)/(` + slugPattern + `)/(` + slugPattern +
		`)/v([1-9][0-9]*)/([A-Za-z0-9][A-Za-z0-9._-]*\.[A-Za-z0-9]+)$`)
)

// Reference is the ADR-0002 section 3.2 event. Metadata is optional and open:
// producers may add site-specific fields, but callers must not depend on any
// particular key being present.
type Reference struct {
	AssetID     string         `json:"asset_id"`
	Kind        string         `json:"kind"`
	StorageKey  string         `json:"storage_key"`
	ContentType string         `json:"content_type"`
	SizeBytes   int64          `json:"size_bytes"`
	SHA256      string         `json:"sha256"`
	StagingURL  string         `json:"staging_url"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

// Parse validates one compact or pretty-printed reference document. Unknown
// fields are accepted so additive ADR changes do not break older services;
// trailing JSON values and non-object metadata are rejected.
func Parse(raw []byte) (Reference, error) {
	var ref Reference
	if len(raw) == 0 {
		return ref, fmt.Errorf("asset reference is empty")
	}
	if len(raw) > MaxReferenceBytes {
		return ref, fmt.Errorf("asset reference is too large: %d bytes, limit %d", len(raw), MaxReferenceBytes)
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&ref); err != nil {
		return ref, fmt.Errorf("asset reference must be one JSON object: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return ref, fmt.Errorf("asset reference must contain exactly one JSON value")
	} else if !errors.Is(err, io.EOF) {
		return ref, fmt.Errorf("asset reference has trailing data: %w", err)
	}

	var rawEnvelope struct {
		Metadata json.RawMessage `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &rawEnvelope); err != nil {
		return ref, fmt.Errorf("asset reference metadata: %w", err)
	}
	if metadata := bytes.TrimSpace(rawEnvelope.Metadata); len(metadata) > 0 && metadata[0] != '{' {
		return ref, fmt.Errorf("metadata must be a JSON object when present")
	}

	if !uuidPattern.MatchString(ref.AssetID) {
		return ref, fmt.Errorf("asset_id must be a canonical UUID")
	}
	ref.AssetID = strings.ToLower(ref.AssetID)

	switch ref.Kind {
	case KindMap, KindPhoto, KindPointCloud:
	default:
		return ref, fmt.Errorf("kind must be one of %s, %s, or %s", KindMap, KindPhoto, KindPointCloud)
	}
	if err := validateStorageKey(ref.Kind, ref.StorageKey); err != nil {
		return ref, err
	}
	mediaType, err := validateContentType(ref.ContentType)
	if err != nil {
		return ref, err
	}
	ref.ContentType = mediaType
	if ref.SizeBytes <= 0 {
		return ref, fmt.Errorf("size_bytes must be a positive integer")
	}
	if !shaPattern.MatchString(ref.SHA256) {
		return ref, fmt.Errorf("sha256 must be exactly 64 hexadecimal characters")
	}
	ref.SHA256 = strings.ToLower(ref.SHA256)
	if err := validateStagingURL(ref.StagingURL); err != nil {
		return ref, err
	}
	return ref, nil
}

func validateStorageKey(kind, key string) error {
	if key == "" {
		return fmt.Errorf("storage_key is required")
	}
	if strings.HasPrefix(key, "/") || strings.Contains(key, `\`) {
		return fmt.Errorf("storage_key must be a relative object key with forward slashes")
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("storage_key contains an empty or traversal path segment")
		}
	}

	switch kind {
	case KindMap:
		if !mapKeyPattern.MatchString(key) {
			return fmt.Errorf("map storage_key must match maps/<site>/<floor>/<map>/v<n>/map.(pgm|yaml|pcd)")
		}
	case KindPhoto:
		if !photoKeyPattern.MatchString(key) {
			return fmt.Errorf("photo storage_key must match photos/<site>/<mission>/<capture>/v<n>/<file>.<ext>")
		}
	case KindPointCloud:
		// ADR-0002 currently places independently produced point clouds under
		// the map root until a future ADR introduces a separate root.
		if !mapKeyPattern.MatchString(key) || !strings.HasSuffix(key, "/map.pcd") {
			return fmt.Errorf("pointcloud storage_key must be a maps/.../v<n>/map.pcd key")
		}
	}
	return nil
}

func validateContentType(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("content_type is required")
	}
	mediaType, _, err := mime.ParseMediaType(trimmed)
	if err != nil || !strings.Contains(mediaType, "/") {
		return "", fmt.Errorf("content_type must be a registered media type such as image/x-portable-graymap")
	}
	return trimmed, nil
}

func validateStagingURL(value string) error {
	if value == "" {
		return fmt.Errorf("staging_url is required")
	}
	u, err := url.Parse(value)
	if err != nil {
		return fmt.Errorf("staging_url is invalid: %w", err)
	}
	if (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Host == "" || u.Hostname() == "" {
		return fmt.Errorf("staging_url must be an absolute http or https URL")
	}
	if u.User != nil {
		return fmt.Errorf("staging_url must not contain credentials")
	}
	if u.Fragment != "" {
		return fmt.Errorf("staging_url must not contain a fragment")
	}
	return nil
}

// Version returns the immutable numeric version embedded in a map or photo
// storage key. Callers that correlate companion artifacts can use it without
// parsing the key themselves.
func (r Reference) Version() (int64, error) {
	parts := strings.Split(r.StorageKey, "/")
	if len(parts) < 2 {
		return 0, fmt.Errorf("storage_key has no version segment")
	}
	segment := parts[len(parts)-2]
	if len(segment) < 2 || segment[0] != 'v' {
		return 0, fmt.Errorf("storage_key has no version segment")
	}
	version, err := strconv.ParseInt(segment[1:], 10, 64)
	if err != nil || version < 1 {
		return 0, fmt.Errorf("storage_key version is invalid")
	}
	return version, nil
}
