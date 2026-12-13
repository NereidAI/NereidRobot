// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Decoders for the fixed-layout sensor messages the fleet already publishes
// (sensor_msgs/Imu, Range, JointState). Structured messages reduce to JSON
// documents so they reuse the existing String EdgeX value type instead of
// growing the neutral type surface, the same pattern as the Odometry codec.
package zenoh

import (
	"encoding/json"
	"fmt"
)

// readHeader skips a std_msgs/Header (stamp sec/nanosec plus frame_id string)
// without surfacing it, since the connector does not map header fields.
func readHeader(r *cdrReader) error {
	if _, err := r.i32(); err != nil {
		return err
	}
	if _, err := r.u32(); err != nil {
		return err
	}
	if _, err := r.cdrString(); err != nil {
		return fmt.Errorf("frame_id: %w", err)
	}
	return nil
}

// vector3JSON is the reduced shape of geometry_msgs/Vector3.
type vector3JSON struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// quaternionJSON is the reduced shape of geometry_msgs/Quaternion.
type quaternionJSON struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
	W float64 `json:"w"`
}

// imuJSON is the documented shape of an Imu resource value:
// orientation quaternion plus angular velocity and linear acceleration
// vectors. Covariances are validated past but never surfaced.
type imuJSON struct {
	Orientation        quaternionJSON `json:"orientation"`
	AngularVelocity    vector3JSON    `json:"angular_velocity"`
	LinearAcceleration vector3JSON    `json:"linear_acceleration"`
}

// decodeImu reads sensor_msgs/Imu and reduces it to a JSON document. The
// three fixed 9-element float64 covariance arrays are bounds-checked skips.
func decodeImu(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	if err := readHeader(r); err != nil {
		return nil, fmt.Errorf("imu header: %w", err)
	}

	orientation := quaternionJSON{}
	if orientation.X, err = r.f64(); err != nil {
		return nil, err
	}
	if orientation.Y, err = r.f64(); err != nil {
		return nil, err
	}
	if orientation.Z, err = r.f64(); err != nil {
		return nil, err
	}
	if orientation.W, err = r.f64(); err != nil {
		return nil, err
	}
	if err := r.skip(9 * 8); err != nil {
		return nil, fmt.Errorf("imu orientation covariance: %w", err)
	}

	angular := vector3JSON{}
	if angular.X, err = r.f64(); err != nil {
		return nil, err
	}
	if angular.Y, err = r.f64(); err != nil {
		return nil, err
	}
	if angular.Z, err = r.f64(); err != nil {
		return nil, err
	}
	if err := r.skip(9 * 8); err != nil {
		return nil, fmt.Errorf("imu angular velocity covariance: %w", err)
	}

	linear := vector3JSON{}
	if linear.X, err = r.f64(); err != nil {
		return nil, err
	}
	if linear.Y, err = r.f64(); err != nil {
		return nil, err
	}
	if linear.Z, err = r.f64(); err != nil {
		return nil, err
	}
	if err := r.skip(9 * 8); err != nil {
		return nil, fmt.Errorf("imu linear acceleration covariance: %w", err)
	}

	raw, err := json.Marshal(imuJSON{
		Orientation:        orientation,
		AngularVelocity:    angular,
		LinearAcceleration: linear,
	})
	if err != nil {
		return nil, fmt.Errorf("encode Imu JSON: %w", err)
	}
	return string(raw), nil
}

// rangeJSON is the documented shape of a Range resource value. The
// radiation_type value is the sensor_msgs/Range enum verbatim (0 ultrasound,
// 1 infrared); the connector does not rename vendor-neutral ROS constants.
type rangeJSON struct {
	RadiationType uint8   `json:"radiation_type"`
	FieldOfView   float64 `json:"field_of_view"`
	Min           float64 `json:"min"`
	Max           float64 `json:"max"`
	Range         float64 `json:"range"`
}

// decodeRange reads sensor_msgs/Range and reduces it to a JSON document.
// After the one-byte radiation_type, each float32 reader applies the CDR
// 4-byte alignment rule, consuming the wire padding.
func decodeRange(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	if err := readHeader(r); err != nil {
		return nil, fmt.Errorf("range header: %w", err)
	}
	doc := rangeJSON{}
	if doc.RadiationType, err = r.u8(); err != nil {
		return nil, err
	}
	fov, err := r.f32()
	if err != nil {
		return nil, err
	}
	doc.FieldOfView = float64(fov)
	minValue, err := r.f32()
	if err != nil {
		return nil, err
	}
	doc.Min = float64(minValue)
	maxValue, err := r.f32()
	if err != nil {
		return nil, err
	}
	doc.Max = float64(maxValue)
	measured, err := r.f32()
	if err != nil {
		return nil, err
	}
	doc.Range = float64(measured)

	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("encode Range JSON: %w", err)
	}
	return string(raw), nil
}

// jointStateJSON is the documented shape of a JointState resource value:
// the four parallel sequences of sensor_msgs/JointState.
type jointStateJSON struct {
	Name     []string  `json:"name"`
	Position []float64 `json:"position"`
	Velocity []float64 `json:"velocity"`
	Effort   []float64 `json:"effort"`
}

// decodeJointState reads sensor_msgs/JointState including its variable-length
// sequences. Each sequence starts with a uint32 length prefix; empty
// sequences are valid and decode to empty slices in the JSON document.
func decodeJointState(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	if err := readHeader(r); err != nil {
		return nil, fmt.Errorf("joint state header: %w", err)
	}

	doc := jointStateJSON{
		Name:     []string{},
		Position: []float64{},
		Velocity: []float64{},
		Effort:   []float64{},
	}

	nameCount, err := r.sequenceLength()
	if err != nil {
		return nil, fmt.Errorf("joint state name sequence: %w", err)
	}
	for i := 0; i < nameCount; i++ {
		name, err := r.cdrString()
		if err != nil {
			return nil, fmt.Errorf("joint state name[%d]: %w", i, err)
		}
		doc.Name = append(doc.Name, name)
	}

	for _, target := range []struct {
		field string
		dst   *[]float64
	}{
		{"position", &doc.Position},
		{"velocity", &doc.Velocity},
		{"effort", &doc.Effort},
	} {
		count, err := r.sequenceLength()
		if err != nil {
			return nil, fmt.Errorf("joint state %s sequence: %w", target.field, err)
		}
		for i := 0; i < count; i++ {
			value, err := r.f64()
			if err != nil {
				return nil, fmt.Errorf("joint state %s[%d]: %w", target.field, i, err)
			}
			*target.dst = append(*target.dst, value)
		}
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("encode JointState JSON: %w", err)
	}
	return string(raw), nil
}
