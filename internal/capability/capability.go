// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package capability defines the middleware-neutral canonical robot
// capabilities shared with NereidAgent and NereidFleet. It owns parameter
// validation, unit and angle normalization, canonical goal-state mapping, and
// the small JSON documents exposed through EdgeX capability resources. ROS 2
// message names, CDR encoding, and vendor mappings stay in the transport
// packages and device templates.
package capability

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
)

// Canonical capability identifiers from the cross-product contract.
const (
	CapabilityStatusBattery      = "status.battery"
	CapabilityStatusPose         = "status.pose"
	CapabilityNavigationStatus   = "navigation.status"
	CapabilityLocomotionVelocity = "locomotion.velocity"
	CapabilityLocomotionStop     = "locomotion.stop"
	CapabilityPostureSet         = "posture.set"
	CapabilityNavigationGoal     = "navigation.goal"
	CapabilityNavigationCancel   = "navigation.cancel"
	CapabilityMediaCaptureStill  = "media.capture_still"
	CapabilityMediaRecordClip    = "media.record_clip"
	CapabilityArtifactCollectLog = "artifact.collect_logs"
)

// EdgeX profile resource names backing each canonical capability or its
// discovery catalog. Resource names stay generic and match the capability
// fragments; the mapping is tested by provisioning conformance.
const (
	ResourceCapabilities      = "Capabilities"
	ResourceStatusBattery     = "StatusBattery"
	ResourceStatusPose        = "StatusPose"
	ResourceNavigationStatus  = "NavigationStatus"
	ResourceLocomotionVel     = "LocomotionVelocity"
	ResourceLocomotionStop    = "LocomotionStop"
	ResourceNavigationGoal    = "NavigationGoal"
	ResourceNavigationCancel  = "NavigationCancel"
	ResourceMediaCaptureStill = "MediaCaptureStill"
	ResourceMediaRecordClip   = "MediaRecordClip"
	ResourceMediaAsset        = "MediaAsset"
)

// Capability classes reported in discovery metadata.
const (
	ClassRead        = "read"
	ClassWrite       = "write"
	ClassStop        = "stop"
	ClassMedia       = "media"
	ClassMaintenance = "maintenance"
)

// Standard capability descriptors kept in one place so the profile
// composition and driver tests can check the advertised IDs.
var standardCatalog = []Descriptor{
	{ID: CapabilityStatusBattery, Class: ClassRead, Resource: ResourceStatusBattery},
	{ID: CapabilityStatusPose, Class: ClassRead, Resource: ResourceStatusPose},
	{ID: CapabilityNavigationStatus, Class: ClassRead, Resource: ResourceNavigationStatus},
	{ID: CapabilityLocomotionVelocity, Class: ClassWrite, Resource: ResourceLocomotionVel},
	{ID: CapabilityLocomotionStop, Class: ClassStop, Resource: ResourceLocomotionStop},
	{ID: CapabilityPostureSet, Class: ClassWrite, Resource: ""},
	{ID: CapabilityNavigationGoal, Class: ClassWrite, Resource: ResourceNavigationGoal},
	{ID: CapabilityNavigationCancel, Class: ClassWrite, Resource: ResourceNavigationCancel},
	{ID: CapabilityMediaCaptureStill, Class: ClassMedia, Resource: ResourceMediaCaptureStill},
	{ID: CapabilityMediaRecordClip, Class: ClassMedia, Resource: ResourceMediaRecordClip},
	{ID: CapabilityArtifactCollectLog, Class: ClassMaintenance, Resource: ""},
}

// Descriptor is one discoverable capability entry. A device omits
// capabilities it does not implement instead of advertising unsupported
// commands.
type Descriptor struct {
	ID       string `json:"id"`
	Class    string `json:"class"`
	Resource string `json:"resource,omitempty"`
}

// Catalog returns a copy of the standard capability catalog definitions.
func Catalog() []Descriptor {
	out := make([]Descriptor, len(standardCatalog))
	copy(out, standardCatalog)
	return out
}

// IsStandard reports whether id is one of the cross-product canonical
// capability identifiers in this catalog version.
func IsStandard(id string) bool {
	for _, descriptor := range standardCatalog {
		if descriptor.ID == id {
			return true
		}
	}
	return false
}

// DescriptorFor returns the standard catalog descriptor for one capability
// identifier. The second return value is false for unknown IDs.
func DescriptorFor(id string) (Descriptor, bool) {
	for _, descriptor := range standardCatalog {
		if descriptor.ID == id {
			return descriptor, true
		}
	}
	return Descriptor{}, false
}

// MarshalCatalog renders a non-null JSON array for discovery. An empty input
// emits [] rather than null, matching the cross-product empty-array rule.
func MarshalCatalog(descriptors []Descriptor) (string, error) {
	if descriptors == nil {
		descriptors = []Descriptor{}
	}
	raw, err := json.Marshal(descriptors)
	if err != nil {
		return "", fmt.Errorf("encode capability catalog: %w", err)
	}
	return string(raw), nil
}

// GoalState is the canonical navigation status vocabulary from the contract.
type GoalState string

const (
	GoalStateIdle      GoalState = "idle"
	GoalStateAccepted  GoalState = "accepted"
	GoalStateExecuting GoalState = "executing"
	GoalStateSucceeded GoalState = "succeeded"
	GoalStateFailed    GoalState = "failed"
	GoalStateCanceled  GoalState = "canceled"
)

// MapGoalState translates a transport-neutral robot goal state or ROS action
// state name into the canonical contract vocabulary. The second return value
// is false for intermediate or unknown states that must be kept as telemetry
// rather than forced into a Fleet transition.
func MapGoalState(raw string) (GoalState, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "idle":
		return GoalStateIdle, true
	case "accepted":
		return GoalStateAccepted, true
	case "executing":
		return GoalStateExecuting, true
	case "succeeded":
		return GoalStateSucceeded, true
	case "aborted", "rejected", "failed", "timeout":
		return GoalStateFailed, true
	case "canceled", "canceling":
		return GoalStateCanceled, true
	default:
		return "", false
	}
}

// BatteryStatus is the status.battery response document.
type BatteryStatus struct {
	LevelPct float64 `json:"level_pct"`
	Charging bool    `json:"charging"`
}

// NormalizeBattery clamps the percentage into the required [0,100] range and
// rejects non-finite input.
func NormalizeBattery(levelPct float64, charging bool) (BatteryStatus, error) {
	if math.IsNaN(levelPct) || math.IsInf(levelPct, 0) {
		return BatteryStatus{}, fmt.Errorf("level_pct must be finite")
	}
	if levelPct < 0 {
		levelPct = 0
	}
	if levelPct > 100 {
		levelPct = 100
	}
	return BatteryStatus{LevelPct: levelPct, Charging: charging}, nil
}

// PoseStatus is the status.pose response document. Frames are limited to map
// and odom in catalog version v1.
type PoseStatus struct {
	XM       float64 `json:"x_m"`
	YM       float64 `json:"y_m"`
	ThetaRad float64 `json:"theta_rad"`
	Frame    string  `json:"frame"`
}

// NewPoseStatus validates and normalizes one canonical pose.
func NewPoseStatus(x, y, theta float64, frame string) (PoseStatus, error) {
	if !isFinite(x) || !isFinite(y) || !isFinite(theta) {
		return PoseStatus{}, fmt.Errorf("pose coordinates must be finite")
	}
	frame = strings.TrimSpace(frame)
	if !ValidFrame(frame) {
		return PoseStatus{}, fmt.Errorf("pose frame must be map or odom, got %q", frame)
	}
	return PoseStatus{XM: x, YM: y, ThetaRad: NormalizeAngle(theta), Frame: frame}, nil
}

// NavigationStatus is the navigation.status response document. RawState keeps
// intermediate wire states (for example canceling or unknown) for telemetry;
// State is the canonical state mapping.
type NavigationStatus struct {
	GoalID      string    `json:"goal_id"`
	State       GoalState `json:"state"`
	ProgressPct *float64  `json:"progress_pct,omitempty"`
	RawState    string    `json:"raw_state,omitempty"`
}

// NewNavigationStatus builds a canonical status document. A state that does
// not map to the canonical vocabulary is rejected so callers can retain the
// previous state and surface the raw telemetry separately.
func NewNavigationStatus(goalID, rawState string, progressPct *float64) (NavigationStatus, error) {
	state, ok := MapGoalState(rawState)
	if !ok {
		return NavigationStatus{}, fmt.Errorf("goal state %q has no canonical mapping", rawState)
	}
	if progressPct != nil {
		if !isFinite(*progressPct) || *progressPct < 0 || *progressPct > 100 {
			return NavigationStatus{}, fmt.Errorf("progress_pct must be a finite number in [0,100]")
		}
	}
	return NavigationStatus{
		GoalID:      goalID,
		State:       state,
		ProgressPct: progressPct,
		RawState:    strings.TrimSpace(rawState),
	}, nil
}

// ValidFrame reports whether frame is in the v1 canonical frame set.
func ValidFrame(frame string) bool {
	return frame == "map" || frame == "odom"
}

// NormalizeAngle wraps an angle in radians into (-pi, pi]. This is the single
// authority for angle normalization before hashing or CDR encoding.
func NormalizeAngle(rad float64) float64 {
	if !isFinite(rad) {
		return rad
	}
	wrapped := math.Mod(rad, 2*math.Pi)
	if wrapped <= -math.Pi {
		wrapped += 2 * math.Pi
	}
	if wrapped > math.Pi {
		wrapped -= 2 * math.Pi
	}
	// Avoid negative zero from modulo on exact multiples.
	if wrapped == 0 {
		return 0
	}
	return wrapped
}

// QuaternionFromYaw returns a unit quaternion for a planar yaw rotation using
// the right-handed REP-103 convention.
func QuaternionFromYaw(yaw float64) (x, y, z, w float64) {
	half := NormalizeAngle(yaw) / 2
	return 0, 0, math.Sin(half), math.Cos(half)
}

// YawFromQuaternion extracts planar yaw from a quaternion, matching the
// odometry decoder convention.
func YawFromQuaternion(x, y, z, w float64) float64 {
	sinyCosp := 2 * (w*z + x*y)
	cosyCosp := 1 - 2*(y*y+z*z)
	return NormalizeAngle(math.Atan2(sinyCosp, cosyCosp))
}

// NavigationGoal is the canonical navigation.goal request after defaults and
// angle normalization.
type NavigationGoal struct {
	XM       float64 `json:"x_m"`
	YM       float64 `json:"y_m"`
	ThetaRad float64 `json:"theta_rad"`
	Frame    string  `json:"frame"`
	GoalID   string  `json:"goal_id,omitempty"`
}

// NavigationCancel is the canonical navigation.cancel request. An empty
// GoalID cancels the active goal.
type NavigationCancel struct {
	GoalID string `json:"goal_id,omitempty"`
}

// LocomotionVelocity is the canonical locomotion.velocity request with SI
// units. VyMps defaults to zero.
type LocomotionVelocity struct {
	VxMps   float64 `json:"vx_mps"`
	VyMps   float64 `json:"vy_mps"`
	WzRadps float64 `json:"wz_radps"`
}

// CaptureStillRequest is the canonical media.capture_still request.
type CaptureStillRequest struct {
	SensorID      string `json:"sensor_id,omitempty"`
	Resolution    string `json:"resolution,omitempty"`
	Format        string `json:"format,omitempty"`
	ArtifactAlias string `json:"artifact_alias,omitempty"`
}

// RecordClipRequest is the canonical media.record_clip request.
type RecordClipRequest struct {
	DurationS     float64 `json:"duration_s"`
	SensorID      string  `json:"sensor_id,omitempty"`
	IncludeAudio  bool    `json:"include_audio,omitempty"`
	ArtifactAlias string  `json:"artifact_alias,omitempty"`
}

// MediaCaptureResult is the response summary returned by media producers and
// emitted for still capture. Bytes never travel in this document.
type MediaCaptureResult struct {
	ArtifactID  string `json:"artifact_id"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"content_type"`
}

const (
	maxLinearMps = 2.0
	maxClipS     = 300.0
	minClipS     = 1.0
)

var goalIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var resolutionPattern = regexp.MustCompile(`^[1-9][0-9]{1,4}x[1-9][0-9]{1,4}$`)

// ValidGoalID reports whether a caller-supplied goal correlation identifier
// is bounded and safe to echo across JSON surfaces.
func ValidGoalID(id string) bool {
	return goalIDPattern.MatchString(id)
}

// ParseNavigationGoal strictly parses a navigation.goal JSON request, applies
// theta/frame defaults, and normalizes the angle into (-pi, pi].
func ParseNavigationGoal(raw []byte) (NavigationGoal, error) {
	var input struct {
		XM       *float64 `json:"x_m"`
		YM       *float64 `json:"y_m"`
		ThetaRad *float64 `json:"theta_rad"`
		Frame    *string  `json:"frame"`
		GoalID   *string  `json:"goal_id"`
	}
	if err := decodeStrict(raw, &input); err != nil {
		return NavigationGoal{}, fmt.Errorf("navigation.goal request: %w", err)
	}
	if input.XM == nil || input.YM == nil {
		return NavigationGoal{}, fmt.Errorf("navigation.goal requires x_m and y_m")
	}
	if !isFinite(*input.XM) || !isFinite(*input.YM) {
		return NavigationGoal{}, fmt.Errorf("navigation.goal coordinates must be finite")
	}
	theta := 0.0
	if input.ThetaRad != nil {
		if !isFinite(*input.ThetaRad) {
			return NavigationGoal{}, fmt.Errorf("navigation.goal theta_rad must be finite")
		}
		theta = *input.ThetaRad
	}
	frame := "map"
	if input.Frame != nil {
		frame = strings.TrimSpace(*input.Frame)
		if frame == "" {
			return NavigationGoal{}, fmt.Errorf("navigation.goal frame must not be empty")
		}
	}
	if !ValidFrame(frame) {
		return NavigationGoal{}, fmt.Errorf("navigation.goal frame must be map or odom, got %q", frame)
	}
	goalID := ""
	if input.GoalID != nil {
		goalID = strings.TrimSpace(*input.GoalID)
		if goalID != "" && !ValidGoalID(goalID) {
			return NavigationGoal{}, fmt.Errorf("navigation.goal goal_id is invalid")
		}
	}
	return NavigationGoal{
		XM:       *input.XM,
		YM:       *input.YM,
		ThetaRad: NormalizeAngle(theta),
		Frame:    frame,
		GoalID:   goalID,
	}, nil
}

// ParseNavigationCancel strictly parses a navigation.cancel request. Empty
// input or an absent goal_id means cancel the active goal.
func ParseNavigationCancel(raw []byte) (NavigationCancel, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return NavigationCancel{}, nil
	}
	var input struct {
		GoalID *string `json:"goal_id"`
	}
	if err := decodeStrict(raw, &input); err != nil {
		return NavigationCancel{}, fmt.Errorf("navigation.cancel request: %w", err)
	}
	cancel := NavigationCancel{}
	if input.GoalID != nil {
		cancel.GoalID = strings.TrimSpace(*input.GoalID)
		if cancel.GoalID != "" && !ValidGoalID(cancel.GoalID) {
			return NavigationCancel{}, fmt.Errorf("navigation.cancel goal_id is invalid")
		}
	}
	return cancel, nil
}

// ParseLocomotionVelocity strictly parses a locomotion.velocity request and
// enforces the cross-brand safety envelope. A differential-drive profile
// rejects nonzero vy_mps.
func ParseLocomotionVelocity(raw []byte, differential bool) (LocomotionVelocity, error) {
	var input struct {
		VxMps   *float64 `json:"vx_mps"`
		VyMps   *float64 `json:"vy_mps"`
		WzRadps *float64 `json:"wz_radps"`
	}
	if err := decodeStrict(raw, &input); err != nil {
		return LocomotionVelocity{}, fmt.Errorf("locomotion.velocity request: %w", err)
	}
	if input.VxMps == nil || input.WzRadps == nil {
		return LocomotionVelocity{}, fmt.Errorf("locomotion.velocity requires vx_mps and wz_radps")
	}
	vy := 0.0
	if input.VyMps != nil {
		vy = *input.VyMps
	}
	v := LocomotionVelocity{VxMps: *input.VxMps, VyMps: vy, WzRadps: *input.WzRadps}
	if !isFinite(v.VxMps) || !isFinite(v.VyMps) || !isFinite(v.WzRadps) {
		return LocomotionVelocity{}, fmt.Errorf("locomotion.velocity fields must be finite")
	}
	if v.VxMps < -maxLinearMps || v.VxMps > maxLinearMps {
		return LocomotionVelocity{}, fmt.Errorf("locomotion.velocity vx_mps=%v outside [-2,2]", v.VxMps)
	}
	if v.VyMps < -maxLinearMps || v.VyMps > maxLinearMps {
		return LocomotionVelocity{}, fmt.Errorf("locomotion.velocity vy_mps=%v outside [-2,2]", v.VyMps)
	}
	if v.WzRadps < -math.Pi || v.WzRadps > math.Pi {
		return LocomotionVelocity{}, fmt.Errorf("locomotion.velocity wz_radps=%v outside [-pi,pi]", v.WzRadps)
	}
	if differential && v.VyMps != 0 {
		return LocomotionVelocity{}, fmt.Errorf("locomotion.velocity vy_mps=%v is unsupported by a differential-drive profile", v.VyMps)
	}
	return v, nil
}

// ParseLocomotionStop validates the argument-free soft-stop request. Accepts
// an empty payload or an empty JSON object.
func ParseLocomotionStop(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	var args map[string]any
	if err := decodeStrict(raw, &args); err != nil || args == nil || len(args) != 0 {
		return fmt.Errorf("locomotion.stop accepts only an empty payload or {}")
	}
	return nil
}

// ParseCaptureStill strictly parses media.capture_still parameters. Format
// defaults to jpeg.
func ParseCaptureStill(raw []byte) (CaptureStillRequest, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	var input struct {
		SensorID      *string `json:"sensor_id"`
		Resolution    *string `json:"resolution"`
		Format        *string `json:"format"`
		ArtifactAlias *string `json:"artifact_alias"`
	}
	if err := decodeStrict(raw, &input); err != nil {
		return CaptureStillRequest{}, fmt.Errorf("media.capture_still request: %w", err)
	}
	req := CaptureStillRequest{Format: "jpeg"}
	if input.SensorID != nil {
		req.SensorID = strings.TrimSpace(*input.SensorID)
		if req.SensorID != "" && (len(req.SensorID) > 64 || !aliasPattern.MatchString(req.SensorID)) {
			return CaptureStillRequest{}, fmt.Errorf("media.capture_still sensor_id is invalid")
		}
	}
	if input.Resolution != nil {
		req.Resolution = strings.TrimSpace(*input.Resolution)
		if req.Resolution != "" && !resolutionPattern.MatchString(req.Resolution) {
			return CaptureStillRequest{}, fmt.Errorf("media.capture_still resolution must be <width>x<height>")
		}
	}
	if input.Format != nil {
		req.Format = strings.ToLower(strings.TrimSpace(*input.Format))
		if req.Format != "jpeg" && req.Format != "png" {
			return CaptureStillRequest{}, fmt.Errorf("media.capture_still format must be jpeg or png")
		}
	}
	if input.ArtifactAlias != nil {
		req.ArtifactAlias = strings.TrimSpace(*input.ArtifactAlias)
		if req.ArtifactAlias != "" && !aliasPattern.MatchString(req.ArtifactAlias) {
			return CaptureStillRequest{}, fmt.Errorf("media.capture_still artifact_alias is invalid")
		}
	}
	return req, nil
}

// ParseRecordClip strictly parses media.record_clip parameters and enforces
// the 1..300 second duration bounds.
func ParseRecordClip(raw []byte) (RecordClipRequest, error) {
	var input struct {
		DurationS     *float64 `json:"duration_s"`
		SensorID      *string  `json:"sensor_id"`
		IncludeAudio  *bool    `json:"include_audio"`
		ArtifactAlias *string  `json:"artifact_alias"`
	}
	if err := decodeStrict(raw, &input); err != nil {
		return RecordClipRequest{}, fmt.Errorf("media.record_clip request: %w", err)
	}
	if input.DurationS == nil {
		return RecordClipRequest{}, fmt.Errorf("media.record_clip requires duration_s")
	}
	duration := *input.DurationS
	if !isFinite(duration) || duration < minClipS || duration > maxClipS {
		return RecordClipRequest{}, fmt.Errorf("media.record_clip duration_s=%v outside [1,300]", duration)
	}
	req := RecordClipRequest{DurationS: duration}
	if input.SensorID != nil {
		req.SensorID = strings.TrimSpace(*input.SensorID)
		if req.SensorID != "" && (len(req.SensorID) > 64 || !aliasPattern.MatchString(req.SensorID)) {
			return RecordClipRequest{}, fmt.Errorf("media.record_clip sensor_id is invalid")
		}
	}
	if input.IncludeAudio != nil {
		req.IncludeAudio = *input.IncludeAudio
	}
	if input.ArtifactAlias != nil {
		req.ArtifactAlias = strings.TrimSpace(*input.ArtifactAlias)
		if req.ArtifactAlias != "" && !aliasPattern.MatchString(req.ArtifactAlias) {
			return RecordClipRequest{}, fmt.Errorf("media.record_clip artifact_alias is invalid")
		}
	}
	return req, nil
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

// decodeStrict decodes exactly one JSON value and rejects unknown fields and
// trailing tokens so malformed capability requests fail closed.
func decodeStrict(raw []byte, target any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errors.New("empty JSON payload")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return errors.New("payload must contain exactly one JSON value")
	} else if !errors.Is(err, io.EOF) {
		return fmt.Errorf("trailing JSON data: %w", err)
	}
	return nil
}
