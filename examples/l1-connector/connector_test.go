// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package demoline

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

func TestFactoryRejectsMissingStreams(t *testing.T) {
	t.Parallel()

	if _, err := NewFactory(nil, io.Discard)(nil, robot.Options{}); err == nil {
		t.Fatal("factory must reject a nil input stream")
	}
}

func TestConnectorLifecycleAndReadings(t *testing.T) {
	t.Parallel()

	inReader, inWriter := io.Pipe()
	var out bytes.Buffer
	emitted := make(chan robot.Reading, 4)

	factory := NewFactory(inReader, &out)
	connector, err := factory(nil, robot.Options{
		DeviceName: "demo-line",
		Emit: func(_ string, readings []robot.Reading) {
			for _, reading := range readings {
				emitted <- reading
			}
		},
	})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if connector.Kind() != Kind {
		t.Fatalf("kind = %q, want %q", connector.Kind(), Kind)
	}
	if err := connector.Connect(context.Background()); err != nil {
		t.Fatalf("connect: %v", err)
	}

	if _, err := io.WriteString(inWriter, "BatteryPercent=87\nState=running\n"); err != nil {
		t.Fatalf("feed frames: %v", err)
	}

	first := waitReading(t, emitted)
	if first.Resource != "BatteryPercent" || first.ValueType != robot.ValueTypeInt32 || first.Value != int32(87) {
		t.Fatalf("numeric reading = %+v", first)
	}
	second := waitReading(t, emitted)
	if second.Resource != "State" || second.ValueType != robot.ValueTypeString || second.Value != "running" {
		t.Fatalf("string reading = %+v", second)
	}

	cached, err := connector.Read(context.Background(), "BatteryPercent")
	if err != nil || cached.Value != int32(87) {
		t.Fatalf("cached read = %+v, %v", cached, err)
	}
	if _, err := connector.Read(context.Background(), "Missing"); err == nil {
		t.Fatal("unknown resource must return an error instead of a zero reading")
	}

	if err := connector.Write(context.Background(), robot.Command{
		Resource: "Command", Payload: `{"linear":{"x":0.1}}`,
	}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := out.String(); got != "Command="+`{"linear":{"x":0.1}}`+"\n" {
		t.Fatalf("outbound frame = %q", got)
	}

	if err := connector.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// Idempotent close is part of the contract.
	if err := connector.Close(); err != nil {
		t.Fatalf("second close must be a no-op: %v", err)
	}
	_ = inWriter.Close()
}

func TestRegistryRegistrationShape(t *testing.T) {
	t.Parallel()

	registry := robot.NewRegistry()
	if err := registry.Register(Kind, NewFactory(bytes.NewReader(nil), io.Discard)); err != nil {
		t.Fatalf("register: %v", err)
	}
	if !registry.Has(Kind) {
		t.Fatal("registry must report the demo kind after registration")
	}
	if err := registry.Register(Kind, NewFactory(bytes.NewReader(nil), io.Discard)); err == nil {
		t.Fatal("duplicate kind registration must be rejected")
	}
	built, err := registry.New(map[string]any{robot.PropertyKind: Kind}, robot.Options{})
	if err != nil {
		t.Fatalf("registry build: %v", err)
	}
	if built.Kind() != Kind {
		t.Fatalf("built connector kind = %q", built.Kind())
	}
}

func waitReading(t *testing.T, ch <-chan robot.Reading) robot.Reading {
	t.Helper()
	select {
	case reading := <-ch:
		return reading
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for an emitted reading")
		return robot.Reading{}
	}
}
