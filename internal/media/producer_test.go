// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edgexfoundry/device-robot/internal/artifact"
	"github.com/edgexfoundry/device-robot/internal/asset"
	"github.com/edgexfoundry/device-robot/internal/capability"
)

func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(0, 0, color.RGBA{R: 200, G: 10, B: 10, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fixedTime() time.Time {
	zone := time.FixedZone("Asia/Shanghai", 8*3600)
	return time.Date(2026, 12, 27, 10, 2, 0, 0, zone)
}

func testMetadata() Metadata {
	return Metadata{
		Site:      "site-a",
		Mission:   "mission-a",
		Capture:   "capture-a",
		TenantID:  "tenant-a",
		DeviceID:  "wheeltec-bot1",
		EdgeID:    "edge-1",
		MissionID: "mission-1",
		JobID:     "job-1",
		StepID:    "s2",
		Correlation: artifact.Correlation{
			SessionID: "session-1",
			RunID:     "run-1",
			JobID:     "job-1",
		},
	}
}

func TestCaptureStillHTTPStagesImmutableReferenceAndManifest(t *testing.T) {
	t.Parallel()

	jpegBytes := testJPEG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(jpegBytes)
	}))
	defer server.Close()

	spool := t.TempDir()
	producer, err := NewProducer(spool, "http://staging.local:8501")
	if err != nil {
		t.Fatal(err)
	}
	producer.Now = fixedTime
	producer.HTTPClient = server.Client()

	req, err := capability.ParseCaptureStill([]byte(`{"sensor_id":"front","format":"jpeg","artifact_alias":"photo-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	first, manifest, err := producer.CaptureStill(context.Background(), StillInput{
		Request:   req,
		SourceURL: server.URL + "/snapshot.jpg",
		Metadata:  testMetadata(),
	})
	if err != nil {
		t.Fatalf("CaptureStill: %v", err)
	}
	if first.AssetID == "" || first.Kind != "photo" {
		t.Fatalf("reference = %+v", first)
	}
	if first.StorageKey != "photos/site-a/mission-a/capture-a/v1/photo-1.jpg" {
		t.Fatalf("storage key = %q", first.StorageKey)
	}
	if first.StagingURL != "http://staging.local:8501/"+first.StorageKey {
		t.Fatalf("staging URL = %q", first.StagingURL)
	}
	sum := sha256.Sum256(jpegBytes)
	wantSHA := hex.EncodeToString(sum[:])
	if first.SHA256 != wantSHA || first.SizeBytes != int64(len(jpegBytes)) || first.ContentType != "image/jpeg" {
		t.Fatalf("reference hash/size/type = %s/%d/%s", first.SHA256, first.SizeBytes, first.ContentType)
	}
	if manifest.ArtifactVersion != artifact.Version || manifest.Kind != artifact.KindImage ||
		manifest.ArtifactID != first.AssetID || manifest.SHA256 != wantSHA {
		t.Fatalf("manifest = %+v", manifest)
	}
	if manifest.Correlation.SessionID != "session-1" || manifest.DeviceID != "wheeltec-bot1" {
		t.Fatalf("manifest correlation = %+v", manifest)
	}
	if manifest.CreatedAt != fixedTime().Format(time.RFC3339Nano) {
		t.Fatalf("created_at = %q", manifest.CreatedAt)
	}
	staged, err := os.ReadFile(filepath.Join(spool, first.StorageKey))
	if err != nil || !bytes.Equal(staged, jpegBytes) {
		t.Fatalf("staged bytes = %d, %v", len(staged), err)
	}
	manifestPath := filepath.Join(spool, "manifests", manifest.ArtifactID+".json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("manifest file: %v", err)
	}
	if _, err := artifact.Parse(raw); err != nil {
		t.Fatalf("stored manifest: %v", err)
	}

	// A second capture chooses v2 and never overwrites v1.
	second, _, err := producer.CaptureStill(context.Background(), StillInput{
		Request:   req,
		SourceURL: server.URL + "/snapshot.jpg",
		Metadata:  testMetadata(),
	})
	if err != nil {
		t.Fatalf("second CaptureStill: %v", err)
	}
	if second.StorageKey != "photos/site-a/mission-a/capture-a/v2/photo-1.jpg" {
		t.Fatalf("second storage key = %q", second.StorageKey)
	}
	if first.AssetID == second.AssetID {
		t.Fatal("artifact IDs must be unique")
	}
}

func TestCaptureStillSupportsPNGAndCommandSource(t *testing.T) {
	t.Parallel()

	pngBytes := testPNG(t)
	producer, err := NewProducer(t.TempDir(), "http://staging.local:8501")
	if err != nil {
		t.Fatal(err)
	}
	producer.Now = fixedTime
	producer.command = func(_ context.Context, _ string, args ...string) error {
		if len(args) == 0 {
			return errors.New("missing output argument")
		}
		output := args[len(args)-1]
		return os.WriteFile(output, pngBytes, 0o600)
	}
	req, err := capability.ParseCaptureStill([]byte(`{"format":"png","resolution":"1280x720"}`))
	if err != nil {
		t.Fatal(err)
	}
	reference, _, err := producer.CaptureStill(context.Background(), StillInput{
		Request:       req,
		SourceCommand: []string{"fake-camera", "--output", "{output}"},
		Metadata:      testMetadata(),
	})
	if err != nil {
		t.Fatalf("CaptureStill command: %v", err)
	}
	if reference.ContentType != "image/png" || !strings.HasSuffix(reference.StorageKey, "/v1/photo.png") {
		t.Fatalf("reference = %+v", reference)
	}
}

func TestCaptureStillRejectsInvalidInputs(t *testing.T) {
	t.Parallel()

	spool := t.TempDir()
	producer, err := NewProducer(spool, "http://staging.local:8501")
	if err != nil {
		t.Fatal(err)
	}
	producer.Now = fixedTime
	jpegReq, _ := capability.ParseCaptureStill(nil)

	badSourceServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			http.Error(w, "nope", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte("not an image"))
	}))
	defer badSourceServer.Close()
	producer.HTTPClient = badSourceServer.Client()

	cases := map[string]StillInput{
		"no source": {
			Request:  jpegReq,
			Metadata: testMetadata(),
		},
		"two sources": {
			Request:       jpegReq,
			SourceURL:     badSourceServer.URL,
			SourceCommand: []string{"true"},
			Metadata:      testMetadata(),
		},
		"invalid source url": {
			Request:   jpegReq,
			SourceURL: "file:///tmp/photo.jpg",
			Metadata:  testMetadata(),
		},
		"non image bytes": {
			Request:   jpegReq,
			SourceURL: badSourceServer.URL + "/junk",
			Metadata:  testMetadata(),
		},
		"http failure": {
			Request:   jpegReq,
			SourceURL: badSourceServer.URL + "/fail",
			Metadata:  testMetadata(),
		},
		"format mismatch": {
			Request:       capability.CaptureStillRequest{Format: "png"},
			SourceCommand: []string{"true"},
			Metadata:      testMetadata(),
		},
		"bad site": {
			Request:       jpegReq,
			SourceCommand: []string{"true"},
			Metadata:      Metadata{Site: "Site A", Mission: "mission-a"},
		},
		"bad retention": {
			Request:       jpegReq,
			SourceCommand: []string{"true"},
			Metadata: func() Metadata {
				m := testMetadata()
				m.Retention = "forever"
				return m
			}(),
		},
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := producer.CaptureStill(context.Background(), input); err == nil {
				t.Fatalf("%s: invalid still input accepted", name)
			}
		})
	}

	// Oversized HTTP body rejected before staging.
	small := *producer
	small.MaxStillBytes = 10
	bigServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(testJPEG(t))
	}))
	defer bigServer.Close()
	small.HTTPClient = bigServer.Client()
	if _, _, err := small.CaptureStill(context.Background(), StillInput{
		Request: jpegReq, SourceURL: bigServer.URL, Metadata: testMetadata(),
	}); err == nil {
		t.Fatal("oversized still must be rejected")
	}

	if _, err := NewProducer("", "http://staging.local"); err == nil {
		t.Fatal("empty spool must be rejected")
	}
	for _, base := range []string{"", "staging.local", "file:///tmp", "http://user:secret@host"} {
		if _, err := NewProducer(spool, base); err == nil {
			t.Fatalf("bad staging base %q accepted", base)
		}
	}

	// A command that fails must surface the failure and stage nothing.
	failing := *producer
	failing.command = func(context.Context, string, ...string) error { return errors.New("camera offline") }
	if _, _, err := failing.CaptureStill(context.Background(), StillInput{
		Request: jpegReq, SourceCommand: []string{"fake-camera"}, Metadata: testMetadata(),
	}); err == nil || !strings.Contains(err.Error(), "camera offline") {
		t.Fatalf("command failure = %v", err)
	}
}

func TestRecordClipBoundsAndStaging(t *testing.T) {
	t.Parallel()

	clipData := []byte("fake-mp4-bytes")
	producer, err := NewProducer(t.TempDir(), "http://staging.local:8501")
	if err != nil {
		t.Fatal(err)
	}
	producer.Now = fixedTime
	producer.command = func(_ context.Context, _ string, args ...string) error {
		if len(args) == 0 {
			return errors.New("missing output")
		}
		return os.WriteFile(args[len(args)-1], clipData, 0o600)
	}
	req, err := capability.ParseRecordClip([]byte(`{"duration_s":5,"include_audio":false,"artifact_alias":"clip-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := producer.RecordClip(context.Background(), ClipInput{
		Request:       req,
		SourceCommand: []string{"fake-ffmpeg", "{output}"},
		Metadata:      testMetadata(),
	})
	if err != nil {
		t.Fatalf("RecordClip: %v", err)
	}
	if manifest.Kind != artifact.KindVideo || manifest.ContentType != "video/mp4" {
		t.Fatalf("manifest = %+v", manifest)
	}
	if manifest.Storage.Key != "videos/site-a/mission-a/capture-a/v1/clip-1.mp4" {
		t.Fatalf("clip key = %q", manifest.Storage.Key)
	}
	sum := sha256.Sum256(clipData)
	if manifest.SHA256 != hex.EncodeToString(sum[:]) || manifest.SizeBytes != int64(len(clipData)) {
		t.Fatalf("clip hash/size = %s/%d", manifest.SHA256, manifest.SizeBytes)
	}
	staged, err := os.ReadFile(filepath.Join(producer.SpoolRoot, manifest.Storage.Key))
	if err != nil || !bytes.Equal(staged, clipData) {
		t.Fatalf("staged clip = %d, %v", len(staged), err)
	}

	tooShort, _ := capability.ParseRecordClip([]byte(`{"duration_s":1}`))
	tooShort.DurationS = 0.5
	if _, err := producer.RecordClip(context.Background(), ClipInput{
		Request: tooShort, SourceCommand: []string{"fake"}, Metadata: testMetadata(),
	}); err == nil {
		t.Fatal("duration below bound must be rejected")
	}
	if _, err := producer.RecordClip(context.Background(), ClipInput{
		Request: req, Metadata: testMetadata(),
	}); err == nil {
		t.Fatal("clip without a source must be rejected")
	}

	failing := *producer
	failing.command = func(context.Context, string, ...string) error { return errors.New("ffmpeg missing") }
	if _, err := failing.RecordClip(context.Background(), ClipInput{
		Request: req, SourceCommand: []string{"fake-ffmpeg"}, Metadata: testMetadata(),
	}); err == nil || !strings.Contains(err.Error(), "ffmpeg missing") {
		t.Fatalf("clip command failure = %v", err)
	}
}

func TestFFmpegClipArgs(t *testing.T) {
	t.Parallel()

	producer := &Producer{FFmpegPath: "/usr/bin/ffmpeg"}
	args := producer.ffmpegClipArgs("rtsp://camera.local/stream", "/tmp/out.mp4", 12.5, false)
	joined := strings.Join(args, " ")
	for _, want := range []string{"/usr/bin/ffmpeg", "-i rtsp://camera.local/stream", "-t 12.500", "-an", "/tmp/out.mp4"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("ffmpeg args %q missing %q", joined, want)
		}
	}
	audio := strings.Join(producer.ffmpegClipArgs("rtsp://camera.local/stream", "/tmp/out.mp4", 5, true), " ")
	if strings.Contains(audio, "-an") {
		t.Fatalf("include_audio=true must not disable audio: %s", audio)
	}
}

func TestReferenceMetadataIsValidJSON(t *testing.T) {
	t.Parallel()

	// Guards the metadata map values (correlation struct) that must survive
	// asset.Parse round-tripping.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(testPNG(t))
	}))
	defer server.Close()
	producer, _ := NewProducer(t.TempDir(), "http://staging.local")
	producer.Now = fixedTime
	producer.HTTPClient = server.Client()
	ref, _, err := producer.CaptureStill(context.Background(), StillInput{
		Request:   capability.CaptureStillRequest{Format: "png"},
		SourceURL: server.URL,
		Metadata:  testMetadata(),
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ref)
	if _, err := asset.Parse(raw); err != nil {
		t.Fatalf("asset reference rejected: %v", err)
	}
}
