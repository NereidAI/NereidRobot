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
// through zenoh-bridge-ros2dds 1.10.2.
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

func TestDecodeSmallIntegersCDR(t *testing.T) {
	t.Parallel()

	// Single-byte primitives sit at stream offset 0 with no padding.
	if v, err := decodeUInt8(mustHexDecode(t, "00010000fa")); err != nil || v != int32(250) {
		t.Fatalf("decodeUInt8 = %v, %v; want 250", v, err)
	}
	if v, err := decodeInt8(mustHexDecode(t, "0001000080")); err != nil || v != int32(-128) {
		t.Fatalf("decodeInt8 = %v, %v; want -128", v, err)
	}

	// Two-byte primitives are 2-byte aligned. Payload: encaps header, one
	// boolean byte, one alignment pad, then the uint16 at stream offset 2.
	padded := mustHexDecode(t, "0001000001002a00")
	r, err := newCDRReader(padded)
	if err != nil {
		t.Fatalf("reader: %v", err)
	}
	if _, err := r.boolean(); err != nil {
		t.Fatalf("boolean: %v", err)
	}
	if v, err := r.u16(); err != nil || v != uint16(42) {
		t.Fatalf("u16 after boolean = %v, %v; want 42 (2-byte alignment)", v, err)
	}
	if v, err := decodeUInt16(mustHexDecode(t, "00010000ffff")); err != nil || v != int32(65535) {
		t.Fatalf("decodeUInt16 = %v, %v; want 65535", v, err)
	}
	if v, err := decodeInt16(mustHexDecode(t, "000100000080")); err != nil || v != int32(-32768) {
		t.Fatalf("decodeInt16 = %v, %v; want -32768", v, err)
	}

	// Truncation must be reported, not zero-filled.
	for name, decode := range map[string]func([]byte) (any, error){
		"uint8":  decodeUInt8,
		"int8":   decodeInt8,
		"uint16": decodeUInt16,
		"int16":  decodeInt16,
	} {
		if _, err := decode(mustHexDecode(t, "00010000")); err == nil {
			t.Fatalf("decode%s accepted a header-only payload", name)
		}
	}
	// A uint16 whose body is missing after the alignment pad following a
	// boolean must fail at the bounds check, not read padding as data.
	truncated, err := newCDRReader(mustHexDecode(t, "000100000100"))
	if err != nil {
		t.Fatalf("reader: %v", err)
	}
	if _, err := truncated.boolean(); err != nil {
		t.Fatalf("boolean: %v", err)
	}
	if _, err := truncated.u16(); err == nil {
		t.Fatal("u16 accepted a truncated aligned payload")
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

func TestEncodeCDRBoolAndInt32(t *testing.T) {
	t.Parallel()

	boolPayload := encodeCDRBool(true)
	if len(boolPayload) != len(cdrLEHeader)+1 {
		t.Fatalf("bool payload = %d bytes, want 5", len(boolPayload))
	}
	if got, err := decodeBool(boolPayload); err != nil || got != true {
		t.Fatalf("bool round trip = %v, %v; want true", got, err)
	}

	intPayload := encodeCDRInt32(-42)
	if len(intPayload) != len(cdrLEHeader)+4 {
		t.Fatalf("int32 payload = %d bytes, want 8", len(intPayload))
	}
	if got, err := decodeInt32(intPayload); err != nil || got != int32(-42) {
		t.Fatalf("int32 round trip = %v, %v; want -42", got, err)
	}
}

func TestBuildWritePayload(t *testing.T) {
	t.Parallel()

	boolPayload, err := buildWritePayload(writeCodecBool, "true")
	if err != nil {
		t.Fatalf("bool payload: %v", err)
	}
	if got, err := decodeBool(boolPayload); err != nil || got != true {
		t.Fatalf("written bool = %v, %v; want true", got, err)
	}
	if _, err := buildWritePayload(writeCodecBool, "garbage"); err == nil {
		t.Fatal("invalid bool string must be rejected")
	}

	intPayload, err := buildWritePayload(writeCodecInt32, "-42")
	if err != nil {
		t.Fatalf("int32 payload: %v", err)
	}
	if got, err := decodeInt32(intPayload); err != nil || got != int32(-42) {
		t.Fatalf("written int32 = %v, %v; want -42", got, err)
	}
	for _, bad := range []string{"", "garbage", "99999999999"} {
		if _, err := buildWritePayload(writeCodecInt32, bad); err == nil {
			t.Fatalf("int32 payload %q must be rejected", bad)
		}
	}

	// Existing codecs keep working through the shared helper.
	if _, err := buildWritePayload(writeCodecTwist, `{"linear":{"x":0.1}}`); err != nil {
		t.Fatalf("twist payload: %v", err)
	}
	if _, err := buildWritePayload(writeCodecString, "hello"); err != nil {
		t.Fatalf("string payload: %v", err)
	}
	if _, err := buildWritePayload("grpc", "x"); err == nil {
		t.Fatal("unknown write codec must be rejected")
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
