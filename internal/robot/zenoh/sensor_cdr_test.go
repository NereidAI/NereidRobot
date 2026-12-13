// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// cdrBuilder is a test-only writer that applies the same alignment rules as
// cdrReader relative to the stream start (payload byte 4). Hand-computed
// fixtures below pin its output, so reader and builder cannot share an
// off-by-alignment mistake silently.
type cdrBuilder struct {
	body []byte
}

func (b *cdrBuilder) padTo(alignment int) {
	if rem := len(b.body) % alignment; rem != 0 {
		b.body = append(b.body, make([]byte, alignment-rem)...)
	}
}

func (b *cdrBuilder) u8(v uint8) {
	b.body = append(b.body, v)
}

func (b *cdrBuilder) u32(v uint32) {
	b.padTo(4)
	var tmp [4]byte
	binary.LittleEndian.PutUint32(tmp[:], v)
	b.body = append(b.body, tmp[:]...)
}

//nolint:gosec // G115: test fixture intentionally reinterprets the int32 wire bits.
func (b *cdrBuilder) i32(v int32) { b.u32(uint32(v)) }

func (b *cdrBuilder) f32(v float32) {
	b.padTo(4)
	var tmp [4]byte
	binary.LittleEndian.PutUint32(tmp[:], math.Float32bits(v))
	b.body = append(b.body, tmp[:]...)
}

func (b *cdrBuilder) f64(v float64) {
	b.padTo(8)
	var tmp [8]byte
	binary.LittleEndian.PutUint64(tmp[:], math.Float64bits(v))
	b.body = append(b.body, tmp[:]...)
}

func (b *cdrBuilder) str(v string) {
	//nolint:gosec // G115: test fixture strings are tiny, so the length cannot overflow.
	b.u32(uint32(len(v) + 1))
	b.body = append(b.body, v...)
	b.body = append(b.body, 0)
}

func (b *cdrBuilder) payload() []byte {
	out := make([]byte, 0, len(cdrLEHeader)+len(b.body))
	out = append(out, cdrLEHeader[:]...)
	return append(out, b.body...)
}

// Hand-computed sensor_msgs/Range body, 32 stream bytes:
// header (sec 100, nanosec 200, empty frame_id), radiation_type 0 at stream
// offset 13, two pad bytes, then four float32 values starting at offset 16.
const fixtureRange = "00010000" + // encapsulation header
	"64000000" + // sec = 100
	"c8000000" + // nanosec = 200
	"01000000" + // frame_id length = 1 (NUL only)
	"00" + // frame_id NUL
	"00" + // radiation_type = 0 (ULTRASOUND)
	"0000" + // alignment pad before the first float32
	"0000003f" + // field_of_view = 0.5
	"0ad7a33c" + // min = 0.02
	"00008040" + // max = 4.0
	"0000a03f" // range = 1.25

func TestDecodeRangeCDR(t *testing.T) {
	t.Parallel()

	// The builder must reproduce the hand-computed wire bytes.
	var b cdrBuilder
	b.i32(100)
	b.u32(200)
	b.str("")
	b.u8(0)
	b.f32(0.5)
	b.f32(0.02)
	b.f32(4.0)
	b.f32(1.25)
	if got := strings.ToUpper(hexEncode(b.payload())); got != strings.ToUpper(fixtureRange) {
		t.Fatalf("builder/hand fixture mismatch:\n got %s\nwant %s", got, fixtureRange)
	}

	raw, err := decodeRange(mustHexDecode(t, fixtureRange))
	if err != nil {
		t.Fatalf("decodeRange: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw.(string)), &doc); err != nil {
		t.Fatalf("range output is not JSON: %v", err)
	}
	if doc["radiation_type"].(float64) != 0 {
		t.Fatalf("radiation_type = %v", doc["radiation_type"])
	}
	// float32 values widen to float64, so compare at float32 precision;
	// 0.02 is not exactly representable in 32 bits.
	approx := func(got, want float64) bool { return math.Abs(got-want) < 1e-6 }
	if doc["field_of_view"].(float64) != 0.5 || !approx(doc["min"].(float64), 0.02) ||
		doc["max"].(float64) != 4.0 || doc["range"].(float64) != 1.25 {
		t.Fatalf("range fields mismatch: %v", doc)
	}
}

func TestDecodeImuCDR(t *testing.T) {
	t.Parallel()

	var b cdrBuilder
	b.i32(7)
	b.u32(9)
	b.str("imu_link")
	// Orientation quaternion.
	b.f64(0.1)
	b.f64(0.2)
	b.f64(0.3)
	b.f64(0.9)
	b.body = append(b.body, make([]byte, 9*8)...) // orientation_covariance
	// Angular velocity.
	b.f64(-0.01)
	b.f64(-0.02)
	b.f64(0.5)
	b.body = append(b.body, make([]byte, 9*8)...) // angular_velocity_covariance
	// Linear acceleration.
	b.f64(0.0)
	b.f64(0.0)
	b.f64(9.81)
	b.body = append(b.body, make([]byte, 9*8)...) // linear_acceleration_covariance

	raw, err := decodeImu(b.payload())
	if err != nil {
		t.Fatalf("decodeImu: %v", err)
	}
	var doc imuJSON
	if err := json.Unmarshal([]byte(raw.(string)), &doc); err != nil {
		t.Fatalf("imu output is not JSON: %v", err)
	}
	if doc.Orientation.W != 0.9 || doc.AngularVelocity.Z != 0.5 ||
		math.Abs(doc.LinearAcceleration.Z-9.81) > 1e-9 {
		t.Fatalf("imu fields mismatch: %+v", doc)
	}
}

func TestDecodeJointStateCDR(t *testing.T) {
	t.Parallel()

	var b cdrBuilder
	b.i32(1)
	b.u32(2)
	b.str("js")
	// name sequence: one element.
	b.u32(1)
	b.str("j0")
	// position sequence: length prefix at stream offset 28, f64 aligned to 32.
	b.u32(1)
	if len(b.body) != 32 {
		t.Fatalf("position element must start at stream offset 32, got %d", len(b.body))
	}
	b.f64(1.5)
	// velocity sequence: length prefix ends at stream offset 44, then the
	// f64 reader aligns to 48 before reading the element.
	b.u32(1)
	if len(b.body) != 44 {
		t.Fatalf("velocity prefix must end at stream offset 44, got %d", len(b.body))
	}
	b.f64(-0.25)
	if len(b.body) != 56 {
		t.Fatalf("velocity element must occupy offsets 48-55, body ends at %d", len(b.body))
	}
	// effort sequence: prefix ends at 60, f64 aligns to 64, body ends at 72.
	b.u32(1)
	if len(b.body) != 60 {
		t.Fatalf("effort prefix must end at stream offset 60, got %d", len(b.body))
	}
	b.f64(0.0)
	if len(b.body) != 72 {
		t.Fatalf("effort element must occupy offsets 64-71, body ends at %d", len(b.body))
	}

	raw, err := decodeJointState(b.payload())
	if err != nil {
		t.Fatalf("decodeJointState: %v", err)
	}
	var doc jointStateJSON
	if err := json.Unmarshal([]byte(raw.(string)), &doc); err != nil {
		t.Fatalf("joint state output is not JSON: %v", err)
	}
	if len(doc.Name) != 1 || doc.Name[0] != "j0" {
		t.Fatalf("name = %v", doc.Name)
	}
	if len(doc.Position) != 1 || doc.Position[0] != 1.5 {
		t.Fatalf("position = %v", doc.Position)
	}
	if len(doc.Velocity) != 1 || doc.Velocity[0] != -0.25 {
		t.Fatalf("velocity = %v", doc.Velocity)
	}
	if len(doc.Effort) != 1 || doc.Effort[0] != 0.0 {
		t.Fatalf("effort = %v", doc.Effort)
	}
}

func TestDecodeJointStateEmptySequences(t *testing.T) {
	t.Parallel()

	// Header (8 stamp bytes plus an empty string: 4-byte length and one NUL =
	// 13 bytes) plus four zero-length sequence prefixes (16 bytes), all
	// 4-byte aligned with no padding, so the body is 29 stream bytes.
	var b cdrBuilder
	b.i32(0)
	b.u32(0)
	b.str("")
	b.u32(0)
	b.u32(0)
	b.u32(0)
	b.u32(0)

	raw, err := decodeJointState(b.payload())
	if err != nil {
		t.Fatalf("decodeJointState empty: %v", err)
	}
	var doc jointStateJSON
	if err := json.Unmarshal([]byte(raw.(string)), &doc); err != nil {
		t.Fatalf("joint state output is not JSON: %v", err)
	}
	if len(doc.Name)+len(doc.Position)+len(doc.Velocity)+len(doc.Effort) != 0 {
		t.Fatalf("expected all-empty sequences, got %+v", doc)
	}
}

func TestDecodeSensorTruncationAndBadHeader(t *testing.T) {
	t.Parallel()

	decode := map[string]func([]byte) (any, error){
		"imu":        decodeImu,
		"range":      decodeRange,
		"jointstate": decodeJointState,
	}
	for name, fn := range decode {
		if _, err := fn(mustHexDecode(t, "00010000")); err == nil {
			t.Fatalf("decode%s accepted a header-only payload", name)
		}
		if _, err := fn(mustHexDecode(t, "00000000")); err == nil {
			t.Fatalf("decode%s accepted a bad encapsulation header", name)
		}
	}

	// A JointState claiming an oversized name sequence must be rejected
	// instead of allocating the slice.
	var b cdrBuilder
	b.i32(0)
	b.u32(0)
	b.str("")
	b.u32(cdrMaxSequenceLength + 1)
	if _, err := decodeJointState(b.payload()); err == nil {
		t.Fatal("decodeJointState accepted an over-long sequence")
	}
}

func hexEncode(raw []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(raw)*2)
	for i, v := range raw {
		out[i*2] = digits[v>>4]
		out[i*2+1] = digits[v&0x0f]
	}
	return string(out)
}
