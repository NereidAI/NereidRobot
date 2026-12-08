// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"sync/atomic"
	"testing"
	"time"

	tinyzenoh "github.com/shabunin/tiny-zenoh-go/zenoh"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

func TestMinIntervalFilter(t *testing.T) {
	t.Parallel()

	sub := subscription{resource: "State", codec: codecFloat64, minInterval: 100 * time.Millisecond}
	c := &Connector{lastEmit: make(map[string]emittedReading)}
	reading := func(v float64) robot.Reading {
		return robot.Reading{Resource: "State", ValueType: robot.ValueTypeFloat64, Value: v}
	}

	base := time.Now()
	if !c.passesFilters(sub, reading(1.0), base) {
		t.Fatal("first sample must always pass")
	}
	if c.passesFilters(sub, reading(2.0), base.Add(50*time.Millisecond)) {
		t.Fatal("sample inside the minimum interval must be suppressed")
	}
	if !c.passesFilters(sub, reading(3.0), base.Add(120*time.Millisecond)) {
		t.Fatal("sample after the minimum interval must pass")
	}
}

func TestMinDeltaNumericFilter(t *testing.T) {
	t.Parallel()

	sub := subscription{resource: "PowerVoltage", codec: codecFloat64, minDelta: 0.1}
	c := &Connector{lastEmit: make(map[string]emittedReading)}
	now := time.Now()

	cases := []struct {
		value float64
		want  bool
	}{
		{1.0, true},   // first sample
		{1.05, false}, // change below threshold
		{1.09, false}, // still below threshold against the last EMITTED value
		{1.2, true},   // exceeds threshold
	}
	for i, tc := range cases {
		got := c.passesFilters(sub, robot.Reading{Resource: "PowerVoltage", Value: tc.value}, now.Add(time.Duration(i)*time.Second))
		if got != tc.want {
			t.Fatalf("value %v: pass=%v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestMinDeltaOdometryFilter(t *testing.T) {
	t.Parallel()

	sub := subscription{resource: "PoseJSON", codec: codecOdometry, minDelta: 0.01}
	c := &Connector{lastEmit: make(map[string]emittedReading)}
	now := time.Now()
	pose := func(x, y, theta float64) robot.Reading {
		raw, _ := json.Marshal(poseJSON{X: x, Y: y, Theta: theta})
		return robot.Reading{
			Resource:  "PoseJSON",
			ValueType: robot.ValueTypeString,
			Value:     string(raw),
		}
	}

	if !c.passesFilters(sub, pose(0, 0, 0), now) {
		t.Fatal("first pose must pass")
	}
	if c.passesFilters(sub, pose(0.005, 0, 0), now.Add(time.Second)) {
		t.Fatal("5 mm move must stay below the 1 cm threshold")
	}
	if !c.passesFilters(sub, pose(0.02, 0, 0), now.Add(2*time.Second)) {
		t.Fatal("2 cm move must pass")
	}
	if !c.passesFilters(sub, pose(0.02, 0, 0.02), now.Add(3*time.Second)) {
		t.Fatal("a yaw change above the threshold must pass even without moving")
	}
}

func TestDefaultFiltersEmitEverything(t *testing.T) {
	t.Parallel()

	sub := subscription{resource: "State", codec: codecFloat64} // zero interval, zero delta
	c := &Connector{lastEmit: make(map[string]emittedReading)}
	now := time.Now()
	for i := 0; i < 5; i++ {
		if !c.passesFilters(sub, robot.Reading{Resource: "State", Value: float64(i)}, now) {
			t.Fatalf("sample %d suppressed with filters disabled", i)
		}
	}
}

// TestHandleCachesSuppressedSample proves throttling only affects Emit: the
// synchronous read cache always tracks the newest sample.
func TestHandleCachesSuppressedSample(t *testing.T) {
	t.Parallel()

	props := map[string]any{
		robot.PropertyKind: robot.KindZenoh,
		PropertyEndpoint:   "tcp/zenoh-bridge:7447",
		PropertySubscriptions: []any{
			map[string]any{
				subPropertyTopic:         "v",
				subPropertyResource:      "State",
				subPropertyType:          codecFloat64,
				subPropertyMinIntervalMs: int64(3600000), // 1h: every later sample is throttled
			},
		},
	}
	var emitted atomic.Int64
	connector, err := NewConnector(props, robot.Options{
		DeviceName: "filter-test",
		Emit:       func(string, []robot.Reading) { emitted.Add(1) },
	})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	c := connector.(*Connector)

	payload := func(v float64) []byte {
		buf := make([]byte, 12)
		copy(buf[:4], cdrLEHeader[:])
		binary.LittleEndian.PutUint64(buf[4:], math.Float64bits(v))
		return buf
	}
	c.handle(tinyzenoh.Sample{KeyExpr: "v", Payload: payload(1.0)})
	c.handle(tinyzenoh.Sample{KeyExpr: "v", Payload: payload(2.0)})

	if got := emitted.Load(); got != 1 {
		t.Fatalf("emitted %d samples, want 1 (second throttled)", got)
	}
	cached, err := c.Read(context.Background(), "State")
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	if cached.Value != 2.0 {
		t.Fatalf("cache holds %v, want the newest value 2.0 despite throttling", cached.Value)
	}
}
