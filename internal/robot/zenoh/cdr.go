// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// CDR encapsulation header for little-endian data without parameters
// (ROS 2 default on the wire): two identifier bytes plus two reserved zero
// bytes. Every payload the ros2dds bridge forwards starts with this header.
var cdrLEHeader = [4]byte{0x00, 0x01, 0x00, 0x00}

// cdrReader is a minimal, allocation-free CDR deserializer for the small
// set of ROS 2 messages the connector maps onto device resources. Alignment
// follows the Common Data Representation rules: every primitive is aligned
// to its own size relative to the start of the CDR stream. The four-byte
// encapsulation header is not part of that stream, so pos is tracked
// relative to stream start (logical offset 0 = payload byte 4); this matches
// captured ROS 2 payloads, where an initial float64 needs no padding.
type cdrReader struct {
	buf []byte
	pos int
}

// newCDRReader validates the encapsulation header and returns a reader
// positioned at the first CDR member.
func newCDRReader(payload []byte) (*cdrReader, error) {
	if len(payload) < len(cdrLEHeader) {
		return nil, fmt.Errorf("CDR payload shorter than encapsulation header: %d bytes", len(payload))
	}
	if payload[0] != cdrLEHeader[0] || payload[1] != cdrLEHeader[1] {
		return nil, fmt.Errorf("unsupported CDR encapsulation: %02x %02x (little-endian plain CDR required)", payload[0], payload[1])
	}
	return &cdrReader{buf: payload, pos: 0}, nil
}

// align advances the stream position to a multiple of size.
func (r *cdrReader) align(size int) {
	if rem := r.pos % size; rem != 0 {
		r.pos += size - rem
	}
}

// need bounds-checks n bytes at the current stream position against the
// physical payload, accounting for the encapsulation header.
func (r *cdrReader) need(n int) error {
	if len(cdrLEHeader)+r.pos+n > len(r.buf) {
		return fmt.Errorf("CDR read out of range: need %d bytes at stream offset %d, payload has %d", n, r.pos, len(r.buf))
	}
	return nil
}

func (r *cdrReader) u8() (uint8, error) {
	if err := r.need(1); err != nil {
		return 0, err
	}
	v := r.buf[len(cdrLEHeader)+r.pos]
	r.pos++
	return v, nil
}

func (r *cdrReader) i8() (int8, error) {
	v, err := r.u8()
	//nolint:gosec // G115: intentional two's-complement reinterpretation of the CDR wire uint8.
	return int8(v), err
}

func (r *cdrReader) u16() (uint16, error) {
	r.align(2)
	if err := r.need(2); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint16(r.buf[len(cdrLEHeader)+r.pos:])
	r.pos += 2
	return v, nil
}

func (r *cdrReader) i16() (int16, error) {
	v, err := r.u16()
	//nolint:gosec // G115: intentional two's-complement reinterpretation of the CDR wire uint16.
	return int16(v), err
}

func (r *cdrReader) u32() (uint32, error) {
	r.align(4)
	if err := r.need(4); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint32(r.buf[len(cdrLEHeader)+r.pos:])
	r.pos += 4
	return v, nil
}

func (r *cdrReader) i32() (int32, error) {
	v, err := r.u32()
	//nolint:gosec // G115: intentional two's-complement reinterpretation of the CDR wire uint32.
	return int32(v), err
}

func (r *cdrReader) f64() (float64, error) {
	r.align(8)
	if err := r.need(8); err != nil {
		return 0, err
	}
	v := math.Float64frombits(binary.LittleEndian.Uint64(r.buf[len(cdrLEHeader)+r.pos:]))
	r.pos += 8
	return v, nil
}

func (r *cdrReader) f32() (float32, error) {
	r.align(4)
	if err := r.need(4); err != nil {
		return 0, err
	}
	v := math.Float32frombits(binary.LittleEndian.Uint32(r.buf[len(cdrLEHeader)+r.pos:]))
	r.pos += 4
	return v, nil
}

func (r *cdrReader) boolean() (bool, error) {
	if err := r.need(1); err != nil {
		return false, err
	}
	v := r.buf[len(cdrLEHeader)+r.pos] != 0
	r.pos++
	return v, nil
}

// cdrString reads a CDR string: uint32 length including the terminating NUL,
// then that many bytes. The NUL is stripped.
func (r *cdrReader) cdrString() (string, error) {
	length, err := r.u32()
	if err != nil {
		return "", err
	}
	if length == 0 {
		return "", errors.New("CDR string length must include the NUL terminator, got 0")
	}
	if err := r.need(int(length)); err != nil {
		return "", err
	}
	start := len(cdrLEHeader) + r.pos
	r.pos += int(length)
	return string(r.buf[start : start+int(length)-1]), nil
}

// cdrStringLimited reads a CDR string but limits the decoded length to maxLen.
// It returns an error if the string exceeds the limit. This is used for
// asset references and other bounded strings to prevent allocation attacks.
func (r *cdrReader) cdrStringLimited(maxLen int) (string, error) {
	length, err := r.u32()
	if err != nil {
		return "", err
	}
	actualLen := int(length) - 1 // exclude NUL terminator
	if actualLen > maxLen {
		return "", fmt.Errorf("CDR string length %d exceeds limit %d", actualLen, maxLen)
	}
	if err := r.need(int(length)); err != nil {
		return "", err
	}
	start := len(cdrLEHeader) + r.pos
	r.pos += int(length)
	return string(r.buf[start : start+actualLen]), nil
}

// skip advances past n stream bytes without interpretation (for example
// covariance arrays the connector does not map).
func (r *cdrReader) skip(n int) error {
	if err := r.need(n); err != nil {
		return err
	}
	r.pos += n
	return nil
}

// cdrMaxSequenceLength bounds variable-length allocations so a malformed
// length prefix cannot make the decoder allocate an oversized slice. Real
// robot JointState messages carry a few dozen elements at most.
const cdrMaxSequenceLength = 4096

// sequenceLength reads the uint32 prefix of a CDR sequence (variable-length
// array). Element alignment after the prefix is handled by the typed read
// methods, which align relative to stream start like every other primitive.
func (r *cdrReader) sequenceLength() (int, error) {
	length, err := r.u32()
	if err != nil {
		return 0, err
	}
	if length > cdrMaxSequenceLength {
		return 0, fmt.Errorf("CDR sequence length %d exceeds limit %d", length, cdrMaxSequenceLength)
	}
	return int(length), nil
}

// Decode functions turn one CDR payload into the Go value carried by a
// robot.Reading. Keep this list aligned with the codec names in properties.go.

// decodeBool reads std_msgs/Bool.
func decodeBool(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	return r.boolean()
}

// decodeInt32 reads std_msgs/Int32.
func decodeInt32(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	return r.i32()
}

// decodeUInt8 reads std_msgs/UInt8 and widens to int32 so the neutral value
// type surface stays limited to the types in the robot package.
func decodeUInt8(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	v, err := r.u8()
	return int32(v), err
}

// decodeInt8 reads std_msgs/Int8 and widens to int32.
func decodeInt8(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	v, err := r.i8()
	return int32(v), err
}

// decodeUInt16 reads std_msgs/UInt16 and widens to int32.
func decodeUInt16(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	v, err := r.u16()
	return int32(v), err
}

// decodeInt16 reads std_msgs/Int16 and widens to int32.
func decodeInt16(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	v, err := r.i16()
	return int32(v), err
}

// decodeFloat64 reads std_msgs/Float64.
func decodeFloat64(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	return r.f64()
}

// decodeFloat32 reads std_msgs/Float32 and widens to float64 so it maps onto
// the existing Float64 neutral value type instead of growing the type surface.
func decodeFloat32(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	v, err := r.f32()
	if err != nil {
		return nil, err
	}
	return float64(v), nil
}

// decodeString reads std_msgs/String.
func decodeString(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	return r.cdrString()
}

// odometry is the only structured message mapped in M1. It carries the pose
// fields the generic profile exposes as PoseJSON; twist and covariance are
// validated past but not surfaced.
type odometry struct {
	X     float64
	Y     float64
	Theta float64
}

// decodeOdometry reads nav_msgs/Odometry and reduces it to the planar pose
// triple. Yaw is extracted from the quaternion following REP-103.
func decodeOdometry(payload []byte) (odometry, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return odometry{}, err
	}
	// std_msgs/Header: stamp (sec, nanosec), frame_id.
	if _, err = r.i32(); err != nil {
		return odometry{}, err
	}
	if _, err = r.u32(); err != nil {
		return odometry{}, err
	}
	if _, err = r.cdrString(); err != nil {
		return odometry{}, fmt.Errorf("odometry frame_id: %w", err)
	}
	// child_frame_id.
	if _, err = r.cdrString(); err != nil {
		return odometry{}, fmt.Errorf("odometry child_frame_id: %w", err)
	}
	x, err := r.f64()
	if err != nil {
		return odometry{}, err
	}
	y, err := r.f64()
	if err != nil {
		return odometry{}, err
	}
	if _, err = r.f64(); err != nil { // z, unused
		return odometry{}, err
	}
	qx, err := r.f64()
	if err != nil {
		return odometry{}, err
	}
	qy, err := r.f64()
	if err != nil {
		return odometry{}, err
	}
	qz, err := r.f64()
	if err != nil {
		return odometry{}, err
	}
	qw, err := r.f64()
	if err != nil {
		return odometry{}, err
	}
	// Pose covariance: 36 float64 values. Skipping it bounds-checks the
	// payload early instead of failing later on truncated messages.
	if err := r.skip(36 * 8); err != nil {
		return odometry{}, fmt.Errorf("odometry pose covariance: %w", err)
	}
	sinyCosp := 2 * (qw*qz + qx*qy)
	cosyCosp := 1 - 2*(qy*qy+qz*qz)
	return odometry{X: x, Y: y, Theta: math.Atan2(sinyCosp, cosyCosp)}, nil
}

// poseJSON is the documented shape of the generic profile's PoseJSON
// resource: {"x":1,"y":0,"theta":0}.
type poseJSON struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Theta float64 `json:"theta"`
}

// decodeOdometryJSON reduces nav_msgs/Odometry to the planar pose JSON
// document stored in the PoseJSON device resource.
func decodeOdometryJSON(payload []byte) (any, error) {
	odom, err := decodeOdometry(payload)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(poseJSON(odom))
	if err != nil {
		return nil, fmt.Errorf("encode PoseJSON: %w", err)
	}
	return string(raw), nil
}

// encodeCDRBool builds a std_msgs/Bool CDR payload: encapsulation header
// followed by one boolean byte, where any non-zero value means true.
func encodeCDRBool(v bool) []byte {
	buf := make([]byte, len(cdrLEHeader)+1)
	copy(buf[:len(cdrLEHeader)], cdrLEHeader[:])
	if v {
		buf[len(cdrLEHeader)] = 1
	}
	return buf
}

// encodeCDRInt32 builds a std_msgs/Int32 CDR payload: encapsulation header
// followed by one 4-byte little-endian value, already aligned at stream
// offset 0.
func encodeCDRInt32(v int32) []byte {
	buf := make([]byte, len(cdrLEHeader)+4)
	copy(buf[:len(cdrLEHeader)], cdrLEHeader[:])
	//nolint:gosec // G115: bit-preserving reinterpretation for the CDR wire uint32.
	binary.LittleEndian.PutUint32(buf[len(cdrLEHeader):], uint32(v))
	return buf
}

// encodeCDRString builds a std_msgs/String CDR payload. The length field
// includes the terminating NUL, matching ROS 2 serialization.
func encodeCDRString(text string) []byte {
	//nolint:gosec // G115: ROS 2 CDR string length is uint32 and inputs are small command payloads.
	length := uint32(len(text) + 1)
	buf := make([]byte, len(cdrLEHeader)+4+len(text)+1)
	copy(buf[:4], cdrLEHeader[:])
	binary.LittleEndian.PutUint32(buf[4:], length)
	copy(buf[8:], text)
	return buf
}

// twistCommand is the JSON shape accepted on a writable twist resource, for
// example {"linear":{"x":0.1},"angular":{"z":0.2}}. Missing fields default to
// zero, matching geometry_msgs/Twist semantics.
type twistCommand struct {
	Linear  twistVector `json:"linear"`
	Angular twistVector `json:"angular"`
}

type twistVector struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// encodeCDRTwist builds a geometry_msgs/Twist payload: encapsulation header
// followed by six float64 values (linear x/y/z, angular x/y/z). The first
// member is at stream offset 0, which is already 8-byte aligned, so no
// physical padding is needed; the payload is 52 bytes.
func encodeCDRTwist(cmd twistCommand) []byte {
	buf := make([]byte, len(cdrLEHeader)+6*8)
	copy(buf[:len(cdrLEHeader)], cdrLEHeader[:])
	off := len(cdrLEHeader)
	values := [6]float64{
		cmd.Linear.X, cmd.Linear.Y, cmd.Linear.Z,
		cmd.Angular.X, cmd.Angular.Y, cmd.Angular.Z,
	}
	for _, v := range values {
		binary.LittleEndian.PutUint64(buf[off:], math.Float64bits(v))
		off += 8
	}
	return buf
}
