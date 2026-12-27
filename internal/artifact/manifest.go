// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package artifact defines the cross-product Artifact v1 manifest and local
// spool handoff used by robot-side media and log producers. Bytes stay on the
// robot filesystem; the manifest carries identifiers, hashes, correlation,
// and upload state only.
package artifact

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	// Version is the Artifact manifest schema coordinate.
	Version = "nereid.artifact/v1"

	// KindImage is one still image artifact.
	KindImage = "image"
	// KindVideo is one recorded clip artifact.
	KindVideo = "video"
	// KindAudio is one audio artifact.
	KindAudio = "audio"
	// KindLog is one log bundle artifact.
	KindLog = "log"
	// KindRosbag is one ROS bag artifact.
	KindRosbag = "rosbag"
	// KindReport is one generated report artifact.
	KindReport = "report"
	// KindOther is any other artifact kind.
	KindOther = "other"

	// RetentionStandard is the default retention class.
	RetentionStandard = "standard"
	// RetentionEvidence is the evidence retention class.
	RetentionEvidence = "evidence"
	// RetentionEphemeral is the ephemeral retention class.
	RetentionEphemeral = "ephemeral"

	// StorageLocalSpool names the robot-local staging provider. Upload to
	// NereidLink remains pending until that service supports this artifact.
	StorageLocalSpool = "local-spool"

	// StorageStatusStaged means the bytes are staged locally and not uploaded.
	StorageStatusStaged = "staged"
)

var shaPattern = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// Correlation mirrors the cross-product correlation identifiers.
type Correlation struct {
	SessionID     string `json:"session_id"`
	RunID         string `json:"run_id"`
	WorkRequestID string `json:"work_request_id"`
	WorkSetID     string `json:"work_set_id"`
	JobID         string `json:"job_id"`
	MissionID     string `json:"mission_id"`
	PlanID        string `json:"plan_id"`
}

// Storage describes where the artifact bytes are stored or should be stored.
type Storage struct {
	Provider string `json:"provider"`
	Key      string `json:"key"`
	Status   string `json:"status"`
}

// Upload carries the chunked upload handoff state. ReceivedChunks always
// serializes as an array, never null.
type Upload struct {
	UploadID       string   `json:"upload_id"`
	ChunkSize      int64    `json:"chunk_size"`
	ReceivedChunks []string `json:"received_chunks"`
}

// Manifest is the nereid.artifact/v1 document.
type Manifest struct {
	ArtifactVersion string      `json:"artifact_version"`
	ArtifactID      string      `json:"artifact_id"`
	TenantID        string      `json:"tenant_id"`
	DeviceID        string      `json:"device_id"`
	EdgeID          string      `json:"edge_id"`
	Correlation     Correlation `json:"correlation"`
	MissionID       string      `json:"mission_id"`
	JobID           string      `json:"job_id"`
	StepID          string      `json:"step_id"`
	Kind            string      `json:"kind"`
	ContentType     string      `json:"content_type"`
	SizeBytes       int64       `json:"size_bytes"`
	SHA256          string      `json:"sha256"`
	CreatedAt       string      `json:"created_at"`
	RetentionClass  string      `json:"retention_class"`
	Storage         Storage     `json:"storage"`
	Upload          Upload      `json:"upload"`
}

// NewUUID returns a random RFC 4122 version 4 UUID.
func NewUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate artifact UUID: %w", err)
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

// Validate checks every required Artifact v1 field and normalizes hashes,
// timestamps, and non-null chunk arrays.
func (m *Manifest) Validate() error {
	if m.ArtifactVersion != Version {
		return fmt.Errorf("artifact_version must be %q", Version)
	}
	if strings.TrimSpace(m.ArtifactID) == "" {
		return fmt.Errorf("artifact_id is required")
	}
	if strings.TrimSpace(m.DeviceID) == "" {
		return fmt.Errorf("device_id is required")
	}
	switch m.Kind {
	case KindImage, KindVideo, KindAudio, KindLog, KindRosbag, KindReport, KindOther:
	default:
		return fmt.Errorf("kind %q is not supported", m.Kind)
	}
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(m.ContentType))
	if err != nil || !strings.Contains(mediaType, "/") {
		return fmt.Errorf("content_type must be a registered media type")
	}
	m.ContentType = strings.TrimSpace(m.ContentType)
	if m.SizeBytes <= 0 {
		return fmt.Errorf("size_bytes must be positive")
	}
	if !shaPattern.MatchString(m.SHA256) {
		return fmt.Errorf("sha256 must be 64 hexadecimal characters")
	}
	m.SHA256 = strings.ToLower(m.SHA256)
	if _, err := time.Parse(time.RFC3339Nano, m.CreatedAt); err != nil {
		return fmt.Errorf("created_at must be RFC3339: %w", err)
	}
	switch m.RetentionClass {
	case RetentionStandard, RetentionEvidence, RetentionEphemeral:
	default:
		return fmt.Errorf("retention_class %q is not supported", m.RetentionClass)
	}
	if strings.TrimSpace(m.Storage.Provider) == "" {
		return fmt.Errorf("storage.provider is required")
	}
	if strings.TrimSpace(m.Storage.Status) == "" {
		return fmt.Errorf("storage.status is required")
	}
	if m.Upload.ReceivedChunks == nil {
		m.Upload.ReceivedChunks = []string{}
	}
	if m.Upload.ChunkSize < 0 {
		return fmt.Errorf("upload.chunk_size must not be negative")
	}
	return nil
}

// MarshalJSON renders the manifest with an empty received_chunks array rather
// than null.
func (m Manifest) MarshalJSON() ([]byte, error) {
	type alias Manifest
	normalized := alias(m)
	if normalized.Upload.ReceivedChunks == nil {
		normalized.Upload.ReceivedChunks = []string{}
	}
	return json.Marshal(normalized)
}

// Parse strictly parses one Artifact v1 manifest document.
func Parse(raw []byte) (Manifest, error) {
	var manifest Manifest
	if len(bytes.TrimSpace(raw)) == 0 {
		return manifest, errors.New("artifact manifest is empty")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, fmt.Errorf("artifact manifest: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return manifest, errors.New("artifact manifest must contain exactly one JSON value")
	} else if !errors.Is(err, io.EOF) {
		return manifest, fmt.Errorf("artifact manifest has trailing data: %w", err)
	}
	if err := manifest.Validate(); err != nil {
		return manifest, err
	}
	return manifest, nil
}

// WriteFile validates and writes one compact manifest JSON file for local
// spool handoff.
func WriteFile(path string, manifest Manifest) error {
	if err := manifest.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return fmt.Errorf("encode artifact manifest: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create manifest directory: %w", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("write artifact manifest: %w", err)
	}
	return nil
}
