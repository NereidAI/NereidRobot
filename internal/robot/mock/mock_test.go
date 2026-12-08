// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package mock

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// TestRegisterAndEmit verifies the factory registration path and the
// ticker-driven async telemetry contract without any external process.
func TestRegisterAndEmit(t *testing.T) {
	t.Parallel()

	registry := robot.NewRegistry()
	if err := Register(registry); err != nil {
		t.Fatalf("register mock factory: %v", err)
	}
	if !registry.Has(robot.KindMock) {
		t.Fatal("registry does not report the mock kind after registration")
	}
	if err := Register(registry); err == nil {
		t.Fatal("duplicate factory registration must be rejected")
	}

	var (
		mu  sync.Mutex
		got []robot.Reading
	)
	opts := robot.Options{
		DeviceName: "test-robot",
		Emit: func(_ string, readings []robot.Reading) {
			mu.Lock()
			got = append(got, readings...)
			mu.Unlock()
		},
	}
	connector, err := registry.New(map[string]any{PropertyPeriodMs: int64(20)}, opts)
	if err != nil {
		t.Fatalf("build mock connector: %v", err)
	}
	if connector.Kind() != robot.KindMock {
		t.Fatalf("kind = %q, want %q", connector.Kind(), robot.KindMock)
	}

	ctx := context.Background()
	if err := connector.Connect(ctx); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := connector.Connect(ctx); err == nil {
		t.Fatal("repeated Connect without Close must fail")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		count := len(got)
		mu.Unlock()
		if count >= 4 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	if len(got) < 4 {
		mu.Unlock()
		t.Fatalf("expected at least one telemetry batch, got %d readings", len(got))
	}
	seen := map[string]bool{}
	for _, reading := range got {
		seen[reading.Resource] = true
	}
	mu.Unlock()
	for _, resource := range []string{ResourceConnected, ResourceBatteryPercent, ResourceState, ResourcePoseJSON} {
		if !seen[resource] {
			t.Fatalf("telemetry batch missing resource %q", resource)
		}
	}

	reading, err := connector.Read(ctx, ResourceBatteryPercent)
	if err != nil {
		t.Fatalf("read cached battery: %v", err)
	}
	if reading.ValueType != robot.ValueTypeInt32 {
		t.Fatalf("battery value type = %q, want Int32", reading.ValueType)
	}

	if err := connector.Write(ctx, robot.Command{Resource: ResourceCommand, Payload: `{"stop":true}`}); err != nil {
		t.Fatalf("write command: %v", err)
	}
	last, err := connector.Read(ctx, ResourceLastCommand)
	if err != nil {
		t.Fatalf("read last command: %v", err)
	}
	if last.Value != `{"stop":true}` {
		t.Fatalf("last command = %v, want the written payload", last.Value)
	}

	if err := connector.Write(ctx, robot.Command{Resource: ResourceState, Payload: "x"}); err == nil {
		t.Fatal("writing a read-only resource must fail")
	}
	if _, err := connector.Read(ctx, "does-not-exist"); err == nil {
		t.Fatal("reading an unknown resource must fail before the first sample")
	}

	if err := connector.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("Close must be idempotent, got %v", err)
	}
}

// TestNewConnectorValidation checks protocol-property validation happens at
// construction time, before any goroutine starts.
func TestNewConnectorValidation(t *testing.T) {
	t.Parallel()

	cases := map[string]any{
		"zero":     int64(0),
		"negative": int64(-1),
		"garbage":  "soon",
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewConnector(map[string]any{PropertyPeriodMs: value}, robot.Options{}); err == nil {
				t.Fatalf("PeriodMs=%v must be rejected", value)
			}
		})
	}

	connector, err := NewConnector(map[string]any{}, robot.Options{})
	if err != nil {
		t.Fatalf("default properties must be accepted: %v", err)
	}
	mockConnector, ok := connector.(*Connector)
	if !ok {
		t.Fatalf("connector type = %T, want *Connector", connector)
	}
	if mockConnector.period != defaultPeriodMs*time.Millisecond {
		t.Fatalf("default period = %v, want %v", mockConnector.period, defaultPeriodMs*time.Millisecond)
	}
}

// TestUnknownKind confirms the registry rejects unregistered transports.
func TestUnknownKind(t *testing.T) {
	t.Parallel()

	registry := robot.NewRegistry()
	if err := Register(registry); err != nil {
		t.Fatal(err)
	}
	_, err := registry.New(map[string]any{robot.PropertyKind: robot.KindZenoh}, robot.Options{})
	if !errors.Is(err, robot.ErrUnknownKind) {
		t.Fatalf("error = %v, want ErrUnknownKind", err)
	}
	if kind := robot.KindFromProps(nil); kind != robot.KindMock {
		t.Fatalf("default kind = %q, want mock", kind)
	}
}
