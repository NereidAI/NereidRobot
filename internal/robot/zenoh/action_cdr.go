// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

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
