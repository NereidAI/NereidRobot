// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"

	"github.com/edgexfoundry/device-robot/internal/capability"
	"github.com/edgexfoundry/device-robot/internal/robot"
)

// ROS 2 action wire status codes from action_msgs/GoalStatus. The concrete
// numeric values are part of the action message specification and must stay
// in sync even though the neutral contract exposes only GoalStatus strings.
const (
	wireGoalStatusUnknown   int8 = 0
	wireGoalStatusAccepted  int8 = 1
	wireGoalStatusExecuting int8 = 2
	wireGoalStatusCanceling int8 = 3
	wireGoalStatusSucceeded int8 = 4
	wireGoalStatusCanceled  int8 = 5
	wireGoalStatusAborted   int8 = 6
)

// actionResult is the decoded shape of an action_msgs GetResult response.
type actionResult struct {
	status robot.GoalStatus
	// body is the raw CDR body of the action-specific result message,
	// starting after the shared status byte and its alignment padding.
	body []byte
}

// appendLE32 writes one little-endian uint32.
func appendLE32(dst []byte, v uint32) []byte {
	//nolint:gosec // G115: explicit byte-lane extraction of a uint32, no overflow semantics.
	return append(dst, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

// appendCDRAlign pads with zeros until the stream offset (position after the
// encapsulation header) is a multiple of size.
func appendCDRAlign(dst []byte, size int) []byte {
	streamOffset := len(dst) - len(cdrLEHeader)
	if rem := streamOffset % size; rem != 0 {
		for i := 0; i < size-rem; i++ {
			dst = append(dst, 0)
		}
	}
	return dst
}

// appendEmptyHeader writes a zeroed std_msgs/Header: zero stamp and an empty
// frame_id string (length 1 for the terminating NUL, then alignment padding).
// Action requests never need a caller-supplied header in this connector.
func appendEmptyHeader(dst []byte) []byte {
	dst = appendLE32(dst, 0) // stamp.sec
	dst = appendLE32(dst, 0) // stamp.nanosec
	dst = appendLE32(dst, 1) // frame_id length including the NUL
	dst = append(dst, 0)
	return appendCDRAlign(dst, 4)
}

// encodeNavigationGoal builds a geometry_msgs/PoseStamped goal body for
// nav2_msgs/NavigateToPose from the canonical capability NavigationGoal. The
// returned bytes are the goal body only (the connector adds the shared
// SendGoal framing and goal UUID). The header frame_id carries the canonical
// frame ("map" or "odom") so the action server resolves the goal in the
// requested frame; yaw is encoded as a unit quaternion.
func encodeNavigationGoal(g capability.NavigationGoal) ([]byte, error) {
	if math.IsNaN(g.XM) || math.IsInf(g.XM, 0) || math.IsNaN(g.YM) || math.IsInf(g.YM, 0) || math.IsNaN(g.ThetaRad) || math.IsInf(g.ThetaRad, 0) {
		return nil, fmt.Errorf("navigation goal coordinates must be finite")
	}
	if !capability.ValidFrame(g.Frame) {
		return nil, fmt.Errorf("navigation goal frame must be map or odom, got %q", g.Frame)
	}
	qx, qy, qz, qw := capability.QuaternionFromYaw(capability.NormalizeAngle(g.ThetaRad))
	buf := make([]byte, 0, len(cdrLEHeader)+12+len(g.Frame)+7*8)
	buf = append(buf, cdrLEHeader[:]...)
	buf = appendLE32(buf, 0) // stamp.sec
	buf = appendLE32(buf, 0) // stamp.nanosec
	buf = appendCDRString(buf, g.Frame)
	buf = appendF64(buf, g.XM)
	buf = appendF64(buf, g.YM)
	buf = appendF64(buf, 0) // z
	buf = appendF64(buf, qx)
	buf = appendF64(buf, qy)
	buf = appendF64(buf, qz)
	buf = appendF64(buf, qw)
	return buf, nil
}

// appendF64 appends one little-endian float64 at the next 8-byte-aligned
// stream offset, padding with zeros as needed.
func appendF64(dst []byte, v float64) []byte {
	dst = appendCDRAlign(dst, 8)
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], math.Float64bits(v))
	return append(dst, b[:]...)
}

// appendCDRString appends one CDR string: uint32 length including the
// terminating NUL, then the bytes.
func appendCDRString(dst []byte, s string) []byte {
	//nolint:gosec // G115: frame names are short validated strings.
	dst = appendLE32(dst, uint32(len(s)+1))
	dst = append(dst, s...)
	return append(dst, 0)
}

// decodeNavigationGoal decodes a geometry_msgs/PoseStamped goal body back
// into the canonical (x, y, theta, frame) tuple, for golden-vector tests
// and any future goal echo inspection.
func decodeNavigationGoal(payload []byte) (capability.NavigationGoal, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return capability.NavigationGoal{}, err
	}
	if _, err := r.i32(); err != nil { // stamp.sec
		return capability.NavigationGoal{}, err
	}
	if _, err := r.u32(); err != nil { // stamp.nanosec
		return capability.NavigationGoal{}, err
	}
	frame, err := r.cdrString()
	if err != nil {
		return capability.NavigationGoal{}, fmt.Errorf("pose frame_id: %w", err)
	}
	x, err := r.f64()
	if err != nil {
		return capability.NavigationGoal{}, err
	}
	y, err := r.f64()
	if err != nil {
		return capability.NavigationGoal{}, err
	}
	if _, err := r.f64(); err != nil { // z
		return capability.NavigationGoal{}, err
	}
	qx, err := r.f64()
	if err != nil {
		return capability.NavigationGoal{}, err
	}
	qy, err := r.f64()
	if err != nil {
		return capability.NavigationGoal{}, err
	}
	qz, err := r.f64()
	if err != nil {
		return capability.NavigationGoal{}, err
	}
	qw, err := r.f64()
	if err != nil {
		return capability.NavigationGoal{}, err
	}
	if !capability.ValidFrame(frame) {
		return capability.NavigationGoal{}, fmt.Errorf("pose frame must be map or odom, got %q", frame)
	}
	return capability.NavigationGoal{
		XM: x, YM: y,
		ThetaRad: capability.YawFromQuaternion(qx, qy, qz, qw),
		Frame:    frame,
	}, nil
}

// sendGoalResponseBodySize is the fixed SendGoal_Response body: one boolean,
// three alignment bytes, and an 8-byte response timestamp.
const sendGoalResponseBodySize = 12

// decodeSendGoalResponse reads the accepted flag from a SendGoal response.
// The server timestamp that follows is validated for length but not surfaced.
func decodeSendGoalResponse(payload []byte) (bool, error) {
	if len(payload) < len(cdrLEHeader)+sendGoalResponseBodySize {
		return false, fmt.Errorf("SendGoal response too short: %d bytes, need %d",
			len(payload), len(cdrLEHeader)+sendGoalResponseBodySize)
	}
	r, err := newCDRReader(payload)
	if err != nil {
		return false, err
	}
	return r.boolean()
}

// encodeGetResultRequest builds an action_msgs/srv/GetResult request carrying
// only the goal UUID.
func encodeGetResultRequest(uuid [16]byte) []byte {
	buf := make([]byte, 0, len(cdrLEHeader)+16)
	buf = append(buf, cdrLEHeader[:]...)
	buf = append(buf, uuid[:]...)
	return buf
}

// decodeGetResultResponse splits a GetResult response into the neutral goal
// status and the raw action-specific result body.
func decodeGetResultResponse(payload []byte) (actionResult, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return actionResult{}, err
	}
	code, err := r.i8()
	if err != nil {
		return actionResult{}, err
	}
	r.align(4)
	body := payload[len(cdrLEHeader)+r.pos:]
	return actionResult{status: mapGoalStatus(code), body: body}, nil
}

// encodeCancelGoalRequest builds an action_msgs/srv/CancelGoal request with a
// one-element GoalInfo array, targeting exactly the given goal UUID rather
// than canceling every goal on the server.
func encodeCancelGoalRequest(uuid [16]byte) []byte {
	buf := make([]byte, 0, len(cdrLEHeader)+44+16)
	buf = append(buf, cdrLEHeader[:]...)
	buf = appendEmptyHeader(buf)
	buf = appendLE32(buf, 1) // goals array length
	buf = appendEmptyHeader(buf)
	buf = append(buf, uuid[:]...)
	return buf
}

// encodeSendGoalRequest builds an action_msgs/srv/SendGoal request: an empty
// header, the 16-byte goal UUID, and the raw action-specific goal body. The
// body is appended at an 8-byte-aligned offset so any goal type up to the
// maximum CDR primitive alignment keeps its self-contained wire layout.
func encodeSendGoalRequest(uuid [16]byte, goalBody []byte) []byte {
	buf := make([]byte, 0, len(cdrLEHeader)+32+len(goalBody)+8)
	buf = append(buf, cdrLEHeader[:]...)
	buf = appendEmptyHeader(buf)
	buf = append(buf, uuid[:]...)
	buf = appendCDRAlign(buf, 8)
	buf = append(buf, goalBody...)
	return buf
}

// decodeCancelGoalResponse reads the CancelGoal return code. The action
// specification defines 0 ERROR_NONE, 1 REJECTED, 2 UNKNOWN_GOAL, and
// 3 GOAL_TERMINAL; the connector leaves interpretation to the caller.
func decodeCancelGoalResponse(payload []byte) (int8, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return 0, err
	}
	return r.i8()
}

// mapGoalStatus translates a ROS 2 action status byte to the neutral
// GoalStatus vocabulary. Unmapped codes surface as unknown rather than
// panicking, so a future server extension degrades to a visible state.
func mapGoalStatus(code int8) robot.GoalStatus {
	switch code {
	case wireGoalStatusAccepted:
		return robot.GoalStatusAccepted
	case wireGoalStatusExecuting:
		return robot.GoalStatusExecuting
	case wireGoalStatusCanceling:
		return robot.GoalStatusCanceling
	case wireGoalStatusSucceeded:
		return robot.GoalStatusSucceeded
	case wireGoalStatusCanceled:
		return robot.GoalStatusCanceled
	case wireGoalStatusAborted:
		return robot.GoalStatusAborted
	default:
		return robot.GoalStatusUnknown
	}
}

// newGoalUUID returns a random RFC 4122 version 4 UUID, the shape ROS 2
// unique_identifier_msgs/UUID expects on the wire.
func newGoalUUID() ([16]byte, error) {
	var uuid [16]byte
	if _, err := rand.Read(uuid[:]); err != nil {
		return uuid, fmt.Errorf("generate goal UUID: %w", err)
	}
	uuid[6] = (uuid[6] & 0x0f) | 0x40 // version 4
	uuid[8] = (uuid[8] & 0x3f) | 0x80 // variant 10xx
	return uuid, nil
}

// goalUUIDToHex renders a UUID as the lowercase hex string carried in goal
// handles.
func goalUUIDToHex(uuid [16]byte) string {
	return hex.EncodeToString(uuid[:])
}

// goalUUIDFromHex parses a 32-character lowercase or uppercase hex UUID.
func goalUUIDFromHex(text string) ([16]byte, error) {
	var uuid [16]byte
	raw, err := hex.DecodeString(text)
	if err != nil || len(raw) != len(uuid) {
		return uuid, fmt.Errorf("goal ID %q must be %d hex characters", text, len(uuid)*2)
	}
	copy(uuid[:], raw)
	return uuid, nil
}

// EncodeNavigationGoal builds a nav2_msgs/NavigateToPose goal body from the
// canonical capability NavigationGoal. The returned bytes are the goal body
// only (the connector adds the shared SendGoal framing, goal UUID, etc.).
func EncodeNavigationGoal(g capability.NavigationGoal) ([]byte, error) {
	return encodeNavigationGoal(g)
}

// decodeNavigationGoalStrict strictly parses a navigation goal JSON payload
// into the canonical capability struct, applying angle normalization.
func DecodeNavigationGoalStrict(raw []byte) (capability.NavigationGoal, error) {
	goal, err := capability.ParseNavigationGoal(raw)
	if err != nil {
		return capability.NavigationGoal{}, err
	}
	// Ensure the angle is normalized (ParseNavigationGoal already does this,
	// but we repeat it here for defense-in-depth).
	goal.ThetaRad = capability.NormalizeAngle(goal.ThetaRad)
	return goal, nil
}
