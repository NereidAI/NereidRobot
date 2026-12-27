// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package media implements model-independent robot-side still and clip
// producers. It acquires bytes from an HTTP snapshot source or an external
// command (for example a ROS camera helper or ffmpeg), validates the result,
// writes it into an immutable local spool, and returns the ADR-0002 asset
// reference plus the Artifact v1 manifest for northbound handoff. It never
// requires NereidInference or a loaded model.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // register JPEG DecodeConfig for still validation
	_ "image/png"  // register PNG DecodeConfig for still validation
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/edgexfoundry/device-robot/internal/artifact"
	"github.com/edgexfoundry/device-robot/internal/asset"
	"github.com/edgexfoundry/device-robot/internal/capability"
)

const (
	defaultMaxStillBytes int64 = 32 << 20
	// defaultMaxClipBytes caps local clip staging; video remains a short
	// bounded clip in v0.0.1 until Link supports chunked upload.
	defaultMaxClipBytes int64 = 512 << 20
	ffmpegDefaultName         = "ffmpeg"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var versionPattern = regexp.MustCompile(`^v([1-9][0-9]*)$`)

// Producer owns one local spool directory and its staging URL prefix.
type Producer struct {
	// SpoolRoot is the local filesystem root for staged bytes and manifests.
	SpoolRoot string
	// StagingBaseURL is the short-lived HTTP locator prefix reported in
	// ADR-0002 reference events. It must be an absolute http(s) URL.
	StagingBaseURL string
	// Now supplies the capture timestamp; nil uses time.Now.
	Now func() time.Time
	// HTTPClient fetches HTTP snapshot URLs; nil uses a bounded default.
	HTTPClient *http.Client
	// MaxStillBytes bounds still fetches; zero uses 32 MiB.
	MaxStillBytes int64
	// MaxClipBytes bounds the staged clip file; zero uses 512 MiB.
	MaxClipBytes int64
	// FFmpegPath selects the ffmpeg binary; empty uses ffmpeg on PATH.
	FFmpegPath string

	command func(ctx context.Context, name string, args ...string) error
}

// Metadata carries the identity and correlation information supplied by the
// caller (NereidAgent/NereidEdge) around a capability request.
type Metadata struct {
	Site          string
	Mission       string
	Capture       string
	TenantID      string
	DeviceID      string
	EdgeID        string
	MissionID     string
	JobID         string
	StepID        string
	Retention     string
	Correlation   artifact.Correlation
	ArtifactAlias string
}

// StillInput asks the producer for one still image. Exactly one of SourceURL
// and SourceCommand must be set. SourceCommand arguments may contain
// "{output}", which is replaced with the temporary output path, or the output
// path is appended as the final argument.
type StillInput struct {
	Request       capability.CaptureStillRequest
	SourceURL     string
	SourceCommand []string
	Metadata      Metadata
}

// ClipInput asks the producer for one bounded video clip.
type ClipInput struct {
	Request       capability.RecordClipRequest
	SourceURL     string
	SourceCommand []string
	Metadata      Metadata
}

// NewProducer validates the spool and staging URL configuration.
func NewProducer(spoolRoot, stagingBaseURL string) (*Producer, error) {
	if strings.TrimSpace(spoolRoot) == "" {
		return nil, fmt.Errorf("spool root is required")
	}
	parsed, err := url.Parse(stagingBaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("staging base URL must be an absolute http or https URL")
	}
	if parsed.User != nil || parsed.Fragment != "" {
		return nil, fmt.Errorf("staging base URL must not contain credentials or a fragment")
	}
	return &Producer{
		SpoolRoot:      filepath.Clean(spoolRoot),
		StagingBaseURL: strings.TrimRight(stagingBaseURL, "/"),
	}, nil
}

// CaptureStill fetches, validates, hashes, and stages one still image. It
// returns the ADR-0002 reference event and the matching Artifact v1 manifest.
func (p *Producer) CaptureStill(ctx context.Context, input StillInput) (asset.Reference, artifact.Manifest, error) {
	format := input.Request.Format
	if format == "" {
		format = "jpeg"
	}
	if format != "jpeg" && format != "png" {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("unsupported still format %q", format)
	}
	if (strings.TrimSpace(input.SourceURL) == "") == (len(input.SourceCommand) == 0) {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("exactly one still source (URL or command) is required")
	}
	maxBytes := p.MaxStillBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxStillBytes
	}

	var data []byte
	var err error
	if input.SourceURL != "" {
		data, err = p.fetchHTTP(ctx, input.SourceURL, maxBytes)
	} else {
		data, err = p.runStillCommand(ctx, input.SourceCommand, maxBytes)
	}
	if err != nil {
		return asset.Reference{}, artifact.Manifest{}, err
	}
	if len(data) == 0 {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("still producer returned no bytes")
	}
	if int64(len(data)) > maxBytes {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("still image exceeds %d byte limit", maxBytes)
	}
	cfg, detected, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("still bytes are not a valid image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("still image has invalid dimensions")
	}
	if detected != format {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("requested format %s but source bytes are %s", format, detected)
	}
	ext := "jpg"
	contentType := "image/jpeg"
	if format == "png" {
		ext = "png"
		contentType = "image/png"
	}
	now := p.now()
	meta, err := p.validateMetadata(input.Metadata, now)
	if err != nil {
		return asset.Reference{}, artifact.Manifest{}, err
	}
	baseName := input.Request.ArtifactAlias
	if baseName == "" {
		baseName = meta.ArtifactAlias
	}
	if baseName == "" {
		baseName = "photo"
	}
	if !slugPattern.MatchString(baseName) {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("artifact alias %q must be a lowercase slug", baseName)
	}
	key, filePath, version, err := p.reserveFile("photos", meta, fmt.Sprintf("%s.%s", baseName, ext))
	if err != nil {
		return asset.Reference{}, artifact.Manifest{}, err
	}
	if err := writeExclusive(filePath, data); err != nil {
		return asset.Reference{}, artifact.Manifest{}, err
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	artifactID, err := artifact.NewUUID()
	if err != nil {
		return asset.Reference{}, artifact.Manifest{}, err
	}
	createdAt := now.Format(time.RFC3339Nano)
	reference := asset.Reference{
		AssetID:     artifactID,
		Kind:        asset.KindPhoto,
		StorageKey:  key,
		ContentType: contentType,
		SizeBytes:   int64(len(data)),
		SHA256:      sha,
		StagingURL:  p.stagingURL(key),
		Metadata: map[string]any{
			"site":        meta.Site,
			"mission":     meta.Mission,
			"capture":     meta.Capture,
			"version":     version,
			"created_at":  createdAt,
			"sensor_id":   input.Request.SensorID,
			"resolution":  input.Request.Resolution,
			"format":      format,
			"device_id":   meta.DeviceID,
			"correlation": meta.Correlation,
		},
	}
	if input.Request.Resolution == "" {
		reference.Metadata["resolution"] = fmt.Sprintf("%dx%d", cfg.Width, cfg.Height)
	}
	referenceRaw, err := json.Marshal(reference)
	if err != nil {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("encode asset reference: %w", err)
	}
	if _, err := asset.Parse(referenceRaw); err != nil {
		return asset.Reference{}, artifact.Manifest{}, fmt.Errorf("invalid asset reference: %w", err)
	}

	manifest := artifact.Manifest{
		ArtifactVersion: artifact.Version,
		ArtifactID:      artifactID,
		TenantID:        meta.TenantID,
		DeviceID:        meta.DeviceID,
		EdgeID:          meta.EdgeID,
		Correlation:     meta.Correlation,
		MissionID:       meta.MissionID,
		JobID:           meta.JobID,
		StepID:          meta.StepID,
		Kind:            artifact.KindImage,
		ContentType:     contentType,
		SizeBytes:       int64(len(data)),
		SHA256:          sha,
		CreatedAt:       createdAt,
		RetentionClass:  meta.Retention,
		Storage: artifact.Storage{
			Provider: artifact.StorageLocalSpool,
			Key:      key,
			Status:   artifact.StorageStatusStaged,
		},
		Upload: artifact.Upload{ReceivedChunks: []string{}},
	}
	if err := p.writeManifest(artifactID, manifest); err != nil {
		return asset.Reference{}, artifact.Manifest{}, err
	}
	return reference, manifest, nil
}

// RecordClip records and stages one local clip through an external command
// (default ffmpeg). The duration bounds come from the canonical request.
func (p *Producer) RecordClip(ctx context.Context, input ClipInput) (artifact.Manifest, error) {
	req := input.Request
	if req.DurationS < 1 || req.DurationS > 300 {
		return artifact.Manifest{}, fmt.Errorf("clip duration %v s outside [1,300]", req.DurationS)
	}
	if (strings.TrimSpace(input.SourceURL) == "") == (len(input.SourceCommand) == 0) {
		return artifact.Manifest{}, fmt.Errorf("exactly one clip source (URL or command) is required")
	}
	maxBytes := p.MaxClipBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxClipBytes
	}
	now := p.now()
	meta, err := p.validateMetadata(input.Metadata, now)
	if err != nil {
		return artifact.Manifest{}, err
	}
	baseName := req.ArtifactAlias
	if baseName == "" {
		baseName = meta.ArtifactAlias
	}
	if baseName == "" {
		baseName = "clip"
	}
	if !slugPattern.MatchString(baseName) {
		return artifact.Manifest{}, fmt.Errorf("artifact alias %q must be a lowercase slug", baseName)
	}
	key, filePath, _, err := p.reserveFile("videos", meta, baseName+".mp4")
	if err != nil {
		return artifact.Manifest{}, err
	}
	tempPath := filepath.Join(filepath.Dir(filePath), "."+filepath.Base(filePath)+".partial")
	defer os.Remove(tempPath)

	args := input.SourceCommand
	if len(args) == 0 {
		args = p.ffmpegClipArgs(input.SourceURL, tempPath, req.DurationS, req.IncludeAudio)
	} else {
		args = substituteOutput(args, tempPath)
	}
	if len(args) == 0 {
		return artifact.Manifest{}, fmt.Errorf("clip command is empty")
	}
	timeout := time.Duration(req.DurationS*float64(time.Second)) + 30*time.Second
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := p.runCommand(runCtx, args[0], args[1:]...); err != nil {
		return artifact.Manifest{}, fmt.Errorf("clip producer: %w", err)
	}
	if err := publishExclusive(tempPath, filePath); err != nil {
		return artifact.Manifest{}, err
	}
	size, sha, err := hashFile(filePath)
	if err != nil {
		return artifact.Manifest{}, err
	}
	if size == 0 {
		return artifact.Manifest{}, fmt.Errorf("clip producer produced no bytes")
	}
	if size > maxBytes {
		_ = os.Remove(filePath)
		return artifact.Manifest{}, fmt.Errorf("clip exceeds %d byte limit", maxBytes)
	}
	artifactID, err := artifact.NewUUID()
	if err != nil {
		return artifact.Manifest{}, err
	}
	manifest := artifact.Manifest{
		ArtifactVersion: artifact.Version,
		ArtifactID:      artifactID,
		TenantID:        meta.TenantID,
		DeviceID:        meta.DeviceID,
		EdgeID:          meta.EdgeID,
		Correlation:     meta.Correlation,
		MissionID:       meta.MissionID,
		JobID:           meta.JobID,
		StepID:          meta.StepID,
		Kind:            artifact.KindVideo,
		ContentType:     "video/mp4",
		SizeBytes:       size,
		SHA256:          sha,
		CreatedAt:       now.Format(time.RFC3339Nano),
		RetentionClass:  meta.Retention,
		Storage: artifact.Storage{
			Provider: artifact.StorageLocalSpool,
			Key:      key,
			Status:   artifact.StorageStatusStaged,
		},
		Upload: artifact.Upload{ReceivedChunks: []string{}},
	}
	if err := p.writeManifest(artifactID, manifest); err != nil {
		return artifact.Manifest{}, err
	}
	return manifest, nil
}

func (p *Producer) ffmpegClipArgs(sourceURL, output string, durationS float64, includeAudio bool) []string {
	binary := p.FFmpegPath
	if binary == "" {
		binary = ffmpegDefaultName
	}
	args := []string{
		binary, "-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-rtsp_transport", "tcp",
		"-i", sourceURL,
		"-t", strconv.FormatFloat(durationS, 'f', 3, 64),
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
	}
	if !includeAudio {
		args = append(args, "-an")
	}
	args = append(args, "-movflags", "+faststart", output)
	return args
}

func (p *Producer) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Producer) validateMetadata(meta Metadata, now time.Time) (Metadata, error) {
	if meta.Site == "" || !slugPattern.MatchString(meta.Site) {
		return meta, fmt.Errorf("site must be a lowercase slug")
	}
	if meta.Mission == "" || !slugPattern.MatchString(meta.Mission) {
		return meta, fmt.Errorf("mission must be a lowercase slug")
	}
	if meta.Capture == "" {
		meta.Capture = now.UTC().Format("20060102T150405Z")
	}
	if !slugPattern.MatchString(meta.Capture) {
		return meta, fmt.Errorf("capture must be a lowercase slug")
	}
	if meta.Retention == "" {
		meta.Retention = artifact.RetentionStandard
	}
	switch meta.Retention {
	case artifact.RetentionStandard, artifact.RetentionEvidence, artifact.RetentionEphemeral:
	default:
		return meta, fmt.Errorf("retention class %q is not supported", meta.Retention)
	}
	if meta.Correlation.MissionID == "" {
		meta.Correlation.MissionID = meta.MissionID
	}
	if meta.Correlation.JobID == "" {
		meta.Correlation.JobID = meta.JobID
	}
	if meta.MissionID == "" {
		meta.MissionID = meta.Correlation.MissionID
	}
	if meta.JobID == "" {
		meta.JobID = meta.Correlation.JobID
	}
	return meta, nil
}

// reserveFile chooses the next immutable v<n> version under the asset root
// without creating the final file, returning the storage key, absolute path,
// and numeric version.
func (p *Producer) reserveFile(root string, meta Metadata, filename string) (string, string, int64, error) {
	baseDir := filepath.Join(p.SpoolRoot, root, meta.Site, meta.Mission, meta.Capture)
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return "", "", 0, fmt.Errorf("create spool directory: %w", err)
	}
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return "", "", 0, fmt.Errorf("read spool directory: %w", err)
	}
	var maxVersion int64
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		matches := versionPattern.FindStringSubmatch(entry.Name())
		if len(matches) != 2 {
			continue
		}
		version, err := strconv.ParseInt(matches[1], 10, 64)
		if err == nil && version > maxVersion {
			maxVersion = version
		}
	}
	version := maxVersion + 1
	versionDir := filepath.Join(baseDir, fmt.Sprintf("v%d", version))
	if err := os.MkdirAll(versionDir, 0o700); err != nil {
		return "", "", 0, fmt.Errorf("create version directory: %w", err)
	}
	abs := filepath.Join(versionDir, filename)
	key := filepath.ToSlash(filepath.Join(root, meta.Site, meta.Mission, meta.Capture, fmt.Sprintf("v%d", version), filename))
	return key, abs, version, nil
}

func (p *Producer) stagingURL(key string) string {
	return p.StagingBaseURL + "/" + key
}

func (p *Producer) writeManifest(artifactID string, manifest artifact.Manifest) error {
	path := filepath.Join(p.SpoolRoot, "manifests", artifactID+".json")
	return artifact.WriteFile(path, manifest)
}

func (p *Producer) fetchHTTP(ctx context.Context, sourceURL string, maxBytes int64) ([]byte, error) {
	parsed, err := url.Parse(sourceURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("snapshot source must be an absolute http or https URL")
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("snapshot source must not contain credentials")
	}
	client := p.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, fmt.Errorf("snapshot request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("snapshot fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("snapshot fetch returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return nil, fmt.Errorf("snapshot content length %d exceeds limit %d", resp.ContentLength, maxBytes)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read snapshot body: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("snapshot exceeds %d byte limit", maxBytes)
	}
	return body, nil
}

func (p *Producer) runStillCommand(ctx context.Context, command []string, maxBytes int64) ([]byte, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("still command is empty")
	}
	tempDir, err := os.MkdirTemp("", "nereid-media-still-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tempDir)
	output := filepath.Join(tempDir, "capture.out")
	args := substituteOutput(command, output)
	if err := p.runCommand(ctx, args[0], args[1:]...); err != nil {
		return nil, fmt.Errorf("still command: %w", err)
	}
	file, err := os.Open(output)
	if err != nil {
		return nil, fmt.Errorf("open still command output: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read still command output: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("still command output exceeds %d byte limit", maxBytes)
	}
	return data, nil
}

func (p *Producer) runCommand(ctx context.Context, name string, args ...string) error {
	if p.command != nil {
		return p.command(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message != "" {
			return fmt.Errorf("%s failed: %w: %s", name, err, message)
		}
		return fmt.Errorf("%s failed: %w", name, err)
	}
	return nil
}

func substituteOutput(command []string, output string) []string {
	args := append([]string(nil), command...)
	replaced := false
	for i, arg := range args {
		if strings.Contains(arg, "{output}") {
			args[i] = strings.ReplaceAll(arg, "{output}", output)
			replaced = true
		}
	}
	if !replaced {
		args = append(args, output)
	}
	return args
}

func writeExclusive(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create staged file: %w", err)
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write staged file: %w", err)
	}
	return nil
}

// publishExclusive moves the completed temporary clip into its immutable
// storage key without ever overwriting an existing file.
func publishExclusive(tempPath, finalPath string) error {
	if _, err := os.Stat(finalPath); err == nil {
		return fmt.Errorf("staged file %s already exists", finalPath)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect staged target: %w", err)
	}
	if err := os.Link(tempPath, finalPath); err != nil {
		return fmt.Errorf("publish staged clip: %w", err)
	}
	return os.Remove(tempPath)
}

func hashFile(path string) (int64, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, "", fmt.Errorf("open staged file: %w", err)
	}
	defer file.Close()
	hasher := sha256.New()
	size, err := io.Copy(hasher, file)
	if err != nil {
		return 0, "", fmt.Errorf("hash staged file: %w", err)
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), nil
}
