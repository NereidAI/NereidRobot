// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

// Hex-encoded CDR fixtures captured from real ROS 2 Humble publishers
// through zenoh-bridge-ros2dds 1.10.2 (see ADR-004 acceptance notes).
const (
	fixtureBool  = "0001000001000000"
	fixtureInt32 = "00010000d6ffffff"
	fixtureFloat = "000100006e861bf0f9210940"
	// std_msgs/Float32 captured from a real Humble publisher; wire value is
	// the 4-byte float 11.758 (the wheeltec PowerVoltage topic type).
	fixtureFloat32 = "00010000c5203c41"
	fixtureString  = "0001000013000000666978747572652d737472696e672d3132330000"
)

func mustHexDecode(t *testing.T, encoded string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return raw
}

func TestDecodeScalarCDR(t *testing.T) {
	t.Parallel()

	if v, err := decodeBool(mustHexDecode(t, fixtureBool)); err != nil || v != true {
		t.Fatalf("decodeBool = %v, %v; want true", v, err)
	}
	if v, err := decodeInt32(mustHexDecode(t, fixtureInt32)); err != nil || v != int32(-42) {
		t.Fatalf("decodeInt32 = %v, %v; want -42", v, err)
	}
	v, err := decodeFloat64(mustHexDecode(t, fixtureFloat))
	if err != nil || math.Abs(v.(float64)-3.14159) > 1e-5 {
		t.Fatalf("decodeFloat64 = %v, %v; want 3.14159", v, err)
	}
	v32, err := decodeFloat32(mustHexDecode(t, fixtureFloat32))
	if err != nil || math.Abs(v32.(float64)-11.758) > 1e-3 {
		t.Fatalf("decodeFloat32 = %v, %v; want 11.758 widened to float64", v32, err)
	}
	if v, err := decodeString(mustHexDecode(t, fixtureString)); err != nil || v != "fixture-string-123" {
		t.Fatalf("decodeString = %v, %v; want fixture-string-123", v, err)
	}
}

func TestDecodeOdometryCDR(t *testing.T) {
	t.Parallel()

	encoded, err := os.ReadFile("testdata/odometry.cdr.hex")
	if err != nil {
		t.Fatalf("read odometry fixture: %v", err)
	}
	payload, err := hex.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		t.Fatalf("decode odometry fixture: %v", err)
	}

	odom, err := decodeOdometry(payload)
	if err != nil {
		t.Fatalf("decodeOdometry: %v", err)
	}
	if math.Abs(odom.X-1.5) > 1e-9 || math.Abs(odom.Y+0.25) > 1e-9 {
		t.Fatalf("position = (%.3f, %.3f), want (1.5, -0.25)", odom.X, odom.Y)
	}
	if math.Abs(odom.Theta-math.Pi/2) > 1e-6 {
		t.Fatalf("theta = %.6f, want pi/2", odom.Theta)
	}

	doc, err := decodeOdometryJSON(payload)
	if err != nil {
		t.Fatalf("decodeOdometryJSON: %v", err)
	}
	// The fixture quaternion was published rounded to 8 decimals, so yaw is
	// only within ~1e-9 of pi/2; compare the JSON document structurally.
	var pose poseJSON
	if err := json.Unmarshal([]byte(doc.(string)), &pose); err != nil {
		t.Fatalf("PoseJSON is not valid JSON: %v (%v)", err, doc)
	}
	if math.Abs(pose.X-1.5) > 1e-9 || math.Abs(pose.Y+0.25) > 1e-9 {
		t.Fatalf("PoseJSON position = (%.3f, %.3f), want (1.5, -0.25)", pose.X, pose.Y)
	}
	if math.Abs(pose.Theta-math.Pi/2) > 1e-6 {
		t.Fatalf("PoseJSON theta = %.9f, want pi/2", pose.Theta)
	}
}

func TestDecodeRejectsBadEncapsulation(t *testing.T) {
	t.Parallel()

	if _, err := decodeBool([]byte{0x00, 0x00, 0x00, 0x00, 0x01}); err == nil {
		t.Fatal("a non-little-endian encapsulation must be rejected")
	}
	if _, err := decodeBool([]byte{0x00, 0x01}); err == nil {
		t.Fatal("a truncated payload must be rejected")
	}
}

func TestEncodeCDRStringRoundTrip(t *testing.T) {
	t.Parallel()

	payload := encodeCDRString("hello")
	if got, err := decodeString(payload); err != nil || got != "hello" {
		t.Fatalf("string round trip = %q, %v", got, err)
	}
	// ROS 2 shape: header, uint32 length incl NUL, bytes + NUL.
	wantLen := 4 + 4 + len("hello") + 1
	if len(payload) != wantLen {
		t.Fatalf("encoded length = %d, want %d", len(payload), wantLen)
	}
}

func TestEncodeCDRTwist(t *testing.T) {
	t.Parallel()

	payload := encodeCDRTwist(twistCommand{
		Linear:  twistVector{X: 0.25},
		Angular: twistVector{Z: -0.5},
	})
	// Encaps header (4) + alignment padding (4) + six float64 (48).
	if len(payload) != 52 {
		t.Fatalf("twist payload = %d bytes, want 52", len(payload))
	}
	r, err := newCDRReader(payload)
	if err != nil {
		t.Fatalf("reader: %v", err)
	}
	if x, err := r.f64(); err != nil || x != 0.25 {
		t.Fatalf("linear.x = %v, %v", x, err)
	}
	if _, err := r.f64(); err != nil { // linear.y
		t.Fatalf("linear.y: %v", err)
	}
	if _, err := r.f64(); err != nil { // linear.z
		t.Fatalf("linear.z: %v", err)
	}
	if _, err := r.f64(); err != nil { // angular.x
		t.Fatalf("angular.x: %v", err)
	}
	if _, err := r.f64(); err != nil { // angular.y
		t.Fatalf("angular.y: %v", err)
	}
	if z, err := r.f64(); err != nil || z != -0.5 {
		t.Fatalf("angular.z = %v, %v", z, err)
	}
}
