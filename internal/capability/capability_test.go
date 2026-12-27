// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"encoding/json"
	"math"
	"testing"
)

func TestGoalStateMapping(t *testing.T) {
	t.Parallel()

	cases := map[string]GoalState{
		"":          GoalStateIdle,
		"idle":      GoalStateIdle,
		"accepted":  GoalStateAccepted,
		"executing": GoalStateExecuting,
		"succeeded": GoalStateSucceeded,
		"rejected":  GoalStateFailed,
		"aborted":   GoalStateFailed,
		"failed":    GoalStateFailed,
		"canceling": GoalStateCanceled,
		"canceled":  GoalStateCanceled,
	}
	for raw, want := range cases {
		got, ok := MapGoalState(raw)
		if !ok || got != want {
			t.Fatalf("MapGoalState(%q) = %q, %v; want %q, true", raw, got, ok, want)
		}
	}
	if got, ok := MapGoalState("unknown"); ok {
		t.Fatalf("unknown state mapped to %q instead of telemetry", got)
	}
	if _, err := NewNavigationStatus("g1", "unknown", nil); err == nil {
		t.Fatal("unknown raw state must not silently become a canonical state")
	}
	bogus := 101.0
	if _, err := NewNavigationStatus("g1", "executing", &bogus); err == nil {
		t.Fatal("progress_pct outside [0,100] must be rejected")
	}
	progress := 42.5
	status, err := NewNavigationStatus("g1", "executing", &progress)
	if err != nil || status.State != GoalStateExecuting || *status.ProgressPct != 42.5 {
		t.Fatalf("status = %+v, %v", status, err)
	}
}

func TestNormalizeAngleAndQuaternion(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   float64
		want float64
	}{
		{0, 0},
		{math.Pi, math.Pi},
		{-math.Pi, math.Pi},
		{3 * math.Pi / 2, -math.Pi / 2},
		{-3 * math.Pi / 2, math.Pi / 2},
		{5 * math.Pi, math.Pi},
		{2 * math.Pi, 0},
	}
	for _, tc := range cases {
		got := NormalizeAngle(tc.in)
		if math.Abs(got-tc.want) > 1e-12 {
			t.Fatalf("NormalizeAngle(%v) = %v, want %v", tc.in, got, tc.want)
		}
		if got <= -math.Pi || got > math.Pi {
			t.Fatalf("NormalizeAngle(%v) = %v outside (-pi,pi]", tc.in, got)
		}
	}

	for _, yaw := range []float64{0, math.Pi / 2, -math.Pi / 2, math.Pi, 1.2345} {
		x, y, z, w := QuaternionFromYaw(yaw)
		if x != 0 || y != 0 {
			t.Fatalf("planar quaternion has x=%v y=%v", x, y)
		}
		if norm := math.Sqrt(x*x + y*y + z*z + w*w); math.Abs(norm-1) > 1e-12 {
			t.Fatalf("quaternion norm = %v", norm)
		}
		if got := YawFromQuaternion(x, y, z, w); math.Abs(got-NormalizeAngle(yaw)) > 1e-12 {
			t.Fatalf("YawFromQuaternion(%v) = %v", yaw, got)
		}
	}
}

func TestParseNavigationGoalDefaultsAndFrame(t *testing.T) {
	t.Parallel()

	goal, err := ParseNavigationGoal([]byte(`{"x_m":1.5,"y_m":-2.25}`))
	if err != nil {
		t.Fatalf("ParseNavigationGoal: %v", err)
	}
	if goal.ThetaRad != 0 || goal.Frame != "map" {
		t.Fatalf("defaults = %+v", goal)
	}

	wrapped, err := ParseNavigationGoal([]byte(`{"x_m":0,"y_m":0,"theta_rad":4.71238898038469,"frame":"odom","goal_id":"goal-1"}`))
	if err != nil {
		t.Fatalf("wrapped goal: %v", err)
	}
	if math.Abs(wrapped.ThetaRad+math.Pi/2) > 1e-12 || wrapped.Frame != "odom" || wrapped.GoalID != "goal-1" {
		t.Fatalf("wrapped goal = %+v", wrapped)
	}
}

func TestParseNavigationGoalRejectsMalformed(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"empty":          ``,
		"not json":       `{`,
		"unknown field":  `{"x_m":1,"y_m":2,"speed":1}`,
		"missing x":      `{"y_m":2}`,
		"missing y":      `{"x_m":1}`,
		"non finite":     `{"x_m":1e999,"y_m":2}`,
		"bad frame":      `{"x_m":1,"y_m":2,"frame":"world"}`,
		"empty frame":    `{"x_m":1,"y_m":2,"frame":""}`,
		"bad goal id":    `{"x_m":1,"y_m":2,"goal_id":"../escape"}`,
		"trailing value": `{"x_m":1,"y_m":2} {"x_m":3,"y_m":4}`,
		"wrong type":     `{"x_m":"1","y_m":2}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseNavigationGoal([]byte(raw)); err == nil {
				t.Fatalf("%s: malformed request accepted", name)
			}
		})
	}
}

func TestParseNavigationCancel(t *testing.T) {
	t.Parallel()

	if c, err := ParseNavigationCancel(nil); err != nil || c.GoalID != "" {
		t.Fatalf("empty cancel = %+v, %v", c, err)
	}
	if c, err := ParseNavigationCancel([]byte(`{}`)); err != nil || c.GoalID != "" {
		t.Fatalf("{} cancel = %+v, %v", c, err)
	}
	if c, err := ParseNavigationCancel([]byte(`{"goal_id":"goal-1"}`)); err != nil || c.GoalID != "goal-1" {
		t.Fatalf("goal cancel = %+v, %v", c, err)
	}
	if _, err := ParseNavigationCancel([]byte(`{"goal_id":"bad id"}`)); err == nil {
		t.Fatal("invalid goal_id must be rejected")
	}
	if _, err := ParseNavigationCancel([]byte(`{"x":1}`)); err == nil {
		t.Fatal("unknown field must be rejected")
	}
}

func TestParseLocomotionVelocityEnvelope(t *testing.T) {
	t.Parallel()

	velocity, err := ParseLocomotionVelocity([]byte(`{"vx_mps":0.5,"wz_radps":-0.25}`), true)
	if err != nil {
		t.Fatalf("velocity: %v", err)
	}
	if velocity.VxMps != 0.5 || velocity.VyMps != 0 || velocity.WzRadps != -0.25 {
		t.Fatalf("velocity = %+v", velocity)
	}
	if _, err := ParseLocomotionVelocity([]byte(`{"vx_mps":0.5,"vy_mps":0.1,"wz_radps":0}`), true); err == nil {
		t.Fatal("differential profile must reject nonzero vy_mps")
	}
	if _, err := ParseLocomotionVelocity([]byte(`{"vx_mps":0.5,"vy_mps":0.1,"wz_radps":0}`), false); err != nil {
		t.Fatalf("holonomic profile rejected vy_mps: %v", err)
	}
	bad := []string{
		`{"vx_mps":2.1,"wz_radps":0}`,
		`{"vx_mps":-2.1,"wz_radps":0}`,
		`{"vx_mps":0,"vy_mps":-2.1,"wz_radps":0}`,
		`{"vx_mps":0,"wz_radps":3.2}`,
		`{"vx_mps":0,"wz_radps":-3.2}`,
		`{"vx_mps":0}`,
		`{"wz_radps":0}`,
		`{"vx_mps":0,"wz_radps":0,"extra":1}`,
		`{"vx_mps":0,"wz_radps":0}{"vx_mps":1,"wz_radps":0}`,
		`{"vx_mps":"0","wz_radps":0}`,
	}
	for _, raw := range bad {
		if _, err := ParseLocomotionVelocity([]byte(raw), false); err == nil {
			t.Fatalf("invalid velocity accepted: %s", raw)
		}
	}
	if err := ParseLocomotionStop(nil); err != nil {
		t.Fatalf("empty stop: %v", err)
	}
	if err := ParseLocomotionStop([]byte(`{}`)); err != nil {
		t.Fatalf("{} stop: %v", err)
	}
	if err := ParseLocomotionStop([]byte(`{"reason":"x"}`)); err == nil {
		t.Fatal("stop arguments must be rejected")
	}
}

func TestParseMediaRequests(t *testing.T) {
	t.Parallel()

	still, err := ParseCaptureStill(nil)
	if err != nil || still.Format != "jpeg" {
		t.Fatalf("still defaults = %+v, %v", still, err)
	}
	still, err = ParseCaptureStill([]byte(`{"sensor_id":"front","resolution":"1280x720","format":"png","artifact_alias":"photo-1"}`))
	if err != nil || still.Format != "png" || still.SensorID != "front" {
		t.Fatalf("still = %+v, %v", still, err)
	}
	for _, raw := range []string{`{"format":"gif"}`, `{"resolution":"big"}`, `{"unknown":1}`} {
		if _, err := ParseCaptureStill([]byte(raw)); err == nil {
			t.Fatalf("bad still accepted: %s", raw)
		}
	}

	clip, err := ParseRecordClip([]byte(`{"duration_s":5}`))
	if err != nil || clip.DurationS != 5 || clip.IncludeAudio {
		t.Fatalf("clip defaults = %+v, %v", clip, err)
	}
	if _, err := ParseRecordClip([]byte(`{"duration_s":0.5}`)); err == nil {
		t.Fatal("duration below 1 s must be rejected")
	}
	if _, err := ParseRecordClip([]byte(`{"duration_s":300.1}`)); err == nil {
		t.Fatal("duration above 300 s must be rejected")
	}
	if _, err := ParseRecordClip([]byte(`{}`)); err == nil {
		t.Fatal("missing duration must be rejected")
	}
}

func TestMarshalCatalogUsesEmptyArray(t *testing.T) {
	t.Parallel()

	raw, err := MarshalCatalog(nil)
	if err != nil || raw != "[]" {
		t.Fatalf("empty catalog = %q, %v", raw, err)
	}
	raw, err = MarshalCatalog([]Descriptor{{ID: CapabilityStatusBattery, Class: ClassRead, Resource: ResourceStatusBattery}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded []Descriptor
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 1 || decoded[0].ID != CapabilityStatusBattery {
		t.Fatalf("decoded catalog = %+v", decoded)
	}
}

func TestJSONDocumentsUseCanonicalFieldNames(t *testing.T) {
	t.Parallel()

	pose, err := NewPoseStatus(1, 2, math.Pi/2, "map")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(pose)
	if string(raw) != `{"x_m":1,"y_m":2,"theta_rad":1.5707963267948966,"frame":"map"}` {
		t.Fatalf("pose JSON = %s", raw)
	}
	battery, err := NormalizeBattery(150, true)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(battery)
	if string(raw) != `{"level_pct":100,"charging":true}` {
		t.Fatalf("battery JSON = %s", raw)
	}
	if _, err := NormalizeBattery(math.NaN(), false); err == nil {
		t.Fatal("NaN battery must be rejected")
	}
}
