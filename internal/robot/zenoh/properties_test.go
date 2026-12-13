// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

func validProps() map[string]any {
	return map[string]any{
		robot.PropertyKind: robot.KindZenoh,
		PropertyEndpoint:   "tcp/zenoh-bridge:7447",
		PropertyNamespace:  "/bot1/",
		PropertySubscriptions: []any{
			map[string]any{
				subPropertyTopic:    "/odom",
				subPropertyResource: "PoseJSON",
				subPropertyType:     codecOdometry,
			},
			map[string]any{
				subPropertyTopic:    "PowerVoltage",
				subPropertyResource: "State",
				subPropertyType:     codecFloat64,
			},
		},
		PropertyWrites: []any{
			map[string]any{
				subPropertyTopic:    "cmd_vel",
				subPropertyResource: "Command",
				subPropertyType:     writeCodecTwist,
			},
		},
	}
}

func TestParseConfigValid(t *testing.T) {
	t.Parallel()

	cfg, err := parseConfig(validProps())
	if err != nil {
		t.Fatalf("valid props rejected: %v", err)
	}
	if cfg.endpoint != "tcp/zenoh-bridge:7447" || cfg.namespace != "bot1" {
		t.Fatalf("endpoint/namespace = %q/%q", cfg.endpoint, cfg.namespace)
	}
	if len(cfg.subscriptions) != 2 {
		t.Fatalf("subscriptions = %d, want 2", len(cfg.subscriptions))
	}
	if got := cfg.subscriptions[0].keyExpr; got != "bot1/odom" {
		t.Fatalf("odom key = %q, want bot1/odom", got)
	}
	write, ok := cfg.writes["Command"]
	if !ok || write.keyExpr != "bot1/cmd_vel" || write.codec != writeCodecTwist {
		t.Fatalf("write mapping = %+v, ok=%v", write, ok)
	}
}

func TestSmallIntegerReadCodecs(t *testing.T) {
	t.Parallel()

	for _, codec := range []string{codecInt8, codecUInt8, codecInt16, codecUInt16} {
		props := map[string]any{
			PropertyEndpoint: "tcp/zenoh-bridge:7447",
			PropertySubscriptions: []any{
				map[string]any{
					subPropertyTopic:    "status",
					subPropertyResource: "StatusWord",
					subPropertyType:     codec,
				},
			},
		}
		cfg, err := parseConfig(props)
		if err != nil {
			t.Fatalf("codec %s rejected: %v", codec, err)
		}
		if cfg.subscriptions[0].codec != codec {
			t.Fatalf("parsed codec = %q, want %s", cfg.subscriptions[0].codec, codec)
		}
		entry, ok := readCodecs()[codec]
		if !ok || entry.valueType != robot.ValueTypeInt32 {
			t.Fatalf("codec %s must widen to %s, got %+v", codec, robot.ValueTypeInt32, entry)
		}
	}

	names := readCodecNames()
	for _, codec := range []string{codecInt8, codecUInt8, codecInt16, codecUInt16} {
		if !slices.Contains(names, codec) {
			t.Fatalf("readCodecNames missing %s: %v", codec, names)
		}
	}
}

func TestScalarWriteCodecs(t *testing.T) {
	t.Parallel()

	for _, codec := range []string{writeCodecBool, writeCodecInt32} {
		props := map[string]any{
			PropertyEndpoint: "tcp/zenoh-bridge:7447",
			PropertySubscriptions: []any{
				map[string]any{
					subPropertyTopic:    "odom",
					subPropertyResource: "PoseJSON",
					subPropertyType:     codecOdometry,
				},
			},
			PropertyWrites: []any{
				map[string]any{
					subPropertyTopic:    "safety",
					subPropertyResource: "EmergencyStop",
					subPropertyType:     codec,
				},
			},
		}
		cfg, err := parseConfig(props)
		if err != nil {
			t.Fatalf("write codec %s rejected: %v", codec, err)
		}
		if got := cfg.writes["EmergencyStop"].codec; got != codec {
			t.Fatalf("parsed write codec = %q, want %s", got, codec)
		}
	}
}

func TestParseConfigRejects(t *testing.T) {
	t.Parallel()

	cases := map[string]map[string]any{
		"missing endpoint": {
			PropertySubscriptions: []any{},
		},
		"subscriptions not a list": {
			PropertyEndpoint:      "tcp/127.0.0.1:7447",
			PropertySubscriptions: "odom",
		},
		"unknown codec": {
			PropertyEndpoint: "tcp/127.0.0.1:7447",
			PropertySubscriptions: []any{
				map[string]any{
					subPropertyTopic:    "odom",
					subPropertyResource: "PoseJSON",
					subPropertyType:     "avro",
				},
			},
		},
		"duplicate resource": {
			PropertyEndpoint: "tcp/127.0.0.1:7447",
			PropertySubscriptions: []any{
				map[string]any{subPropertyTopic: "a", subPropertyResource: "State", subPropertyType: codecString},
				map[string]any{subPropertyTopic: "b", subPropertyResource: "State", subPropertyType: codecBool},
			},
		},
		"unknown write codec": {
			PropertyEndpoint: "tcp/127.0.0.1:7447",
			PropertySubscriptions: []any{
				map[string]any{subPropertyTopic: "a", subPropertyResource: "State", subPropertyType: codecString},
			},
			PropertyWrites: []any{
				map[string]any{subPropertyTopic: "b", subPropertyResource: "Command", subPropertyType: "grpc"},
			},
		},
	}
	for name, props := range cases {
		if _, err := parseConfig(props); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
}

// TestParseConfigStringifiedLists mirrors how the EdgeX UI and northbound
// provisioning forms submit nested protocol properties: the lists arrive as
// JSON text rather than decoded arrays. Both shapes must validate identically.
func TestParseConfigStringifiedLists(t *testing.T) {
	t.Parallel()

	props := map[string]any{
		robot.PropertyKind: robot.KindZenoh,
		PropertyEndpoint:   "tcp/zenoh-bridge:7447",
		PropertyNamespace:  "bot1",
		PropertySubscriptions: `[
			{"Topic":"odom","Resource":"PoseJSON","Type":"odometry"},
			{"Topic":"PowerVoltage","Resource":"PowerVoltage","Type":"float32"}
		]`,
		PropertyWrites: `[{"Topic":"cmd_vel","Resource":"Command","Type":"twist"}]`,
	}

	cfg, err := parseConfig(props)
	if err != nil {
		t.Fatalf("stringified lists rejected: %v", err)
	}
	if len(cfg.subscriptions) != 2 || cfg.subscriptions[0].keyExpr != "bot1/odom" {
		t.Fatalf("unexpected subscriptions: %+v", cfg.subscriptions)
	}
	if w, ok := cfg.writes["Command"]; !ok || w.keyExpr != "bot1/cmd_vel" {
		t.Fatalf("unexpected writes: %+v", cfg.writes)
	}

	if _, err := parseConfig(map[string]any{
		PropertyEndpoint:      "tcp/zenoh-bridge:7447",
		PropertySubscriptions: "not-json",
	}); err == nil {
		t.Fatal("malformed subscription string must be rejected")
	}
}

func TestKeyJoinAndNormalize(t *testing.T) {
	t.Parallel()

	if got := joinKey("/bot1/", "/odom"); got != "bot1/odom" {
		t.Fatalf("joinKey = %q", got)
	}
	if got := joinKey("", "/odom"); got != "odom" {
		t.Fatalf("joinKey without namespace = %q", got)
	}
}

// TestConnectDoesNotBlockOnUnreachableBridge guards the deadlock regression
// where Connect emitted the initial Connected state on the caller's stack
// while the driver held its device lock (Emit takes the same lock). Connect
// must return quickly even when no bridge is reachable; all Emit callbacks
// happen on the watchdog goroutine instead.
func TestConnectDoesNotBlockOnUnreachableBridge(t *testing.T) {
	props := validProps()
	props[PropertyEndpoint] = "tcp/127.0.0.1:1"

	emitted := make(chan struct{}, 1)
	connector, err := NewConnector(props, robot.Options{
		DeviceName: "unreachable",
		Emit:       func(string, []robot.Reading) { emitted <- struct{}{} },
	})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	// Open is allowed to fail or succeed; the invariant is that it never
	// blocks long enough to approach the context deadline.
	_ = connector.Connect(ctx)
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Fatalf("Connect blocked for %s on an unreachable bridge; it must return promptly", elapsed)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// TestFactoryAndCloseWithoutConnect guards lifecycle ordering: ValidateDevice
// builds a connector without connecting, and Close must stay a safe no-op.
func TestFactoryAndCloseWithoutConnect(t *testing.T) {
	t.Parallel()

	registry := robot.NewRegistry()
	if err := Register(registry); err != nil {
		t.Fatalf("register: %v", err)
	}
	connector, err := registry.New(validProps(), robot.Options{DeviceName: "bot1"})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if connector.Kind() != robot.KindZenoh {
		t.Fatalf("kind = %q", connector.Kind())
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("Close before Connect must be a no-op: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("double Close must stay idempotent: %v", err)
	}
	if _, err := connector.Read(context.Background(), "State"); err == nil {
		t.Fatal("Read before any sample must report a missing cache entry")
	}
}
