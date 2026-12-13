// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package mock implements an in-process robot connector. It needs no ROS 2
// installation, network broker, or hardware and is the transport backing the
// unit tests, CI, and local development while real robot hardware is
// unavailable. Production transports (the planned Zenoh/ROS 2 bridge first)
// implement the same robot.Connector contract and register their own kind.
package mock

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// Resource names emitted or accepted by the mock connector. They match the
// shipped nereid-robot-telemetry device profile resources.
const (
	ResourceConnected      = "Connected"
	ResourceBatteryPercent = "BatteryPercent"
	ResourceState          = "State"
	ResourcePoseJSON       = "PoseJSON"
	ResourceLastCommand    = "LastCommand"
	ResourceCommand        = "Command"
)

// PropertyPeriodMs selects the telemetry tick interval; the default keeps
// test runs fast while staying above timer granularity.
const PropertyPeriodMs = "PeriodMs"

const (
	defaultPeriodMs = 1000
	stateRunning    = "RUNNING"
)

// Register installs the mock factory under robot.KindMock on the given
// registry. It is called from the driver's Initialize hook.
func Register(registry *robot.Registry) error {
	return registry.Register(robot.KindMock, NewConnector)
}

// Connector generates deterministic canned telemetry on a ticker and records
// the last command it received. It is safe for concurrent use.
type Connector struct {
	kind   string
	period time.Duration
	opts   robot.Options

	mu        sync.Mutex
	last      map[string]robot.Reading
	goals     map[string]mockGoal
	goalSeq   uint64
	connected bool
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// NewConnector is the registered robot.Factory.
func NewConnector(props map[string]any, opts robot.Options) (robot.Connector, error) {
	periodMs := int64(defaultPeriodMs)
	if raw, ok := props[PropertyPeriodMs]; ok {
		parsed, err := toInt64(raw)
		if err != nil {
			return nil, fmt.Errorf("mock %s: %w", PropertyPeriodMs, err)
		}
		if parsed <= 0 {
			return nil, fmt.Errorf("mock %s must be > 0, got %d", PropertyPeriodMs, parsed)
		}
		periodMs = parsed
	}
	return &Connector{
		kind:   robot.KindMock,
		period: time.Duration(periodMs) * time.Millisecond,
		opts:   opts,
		last:   make(map[string]robot.Reading),
		goals:  make(map[string]mockGoal),
	}, nil
}

// Kind returns the registry selector.
func (c *Connector) Kind() string {
	return c.kind
}

// Connect starts the telemetry ticker. Repeated Connect calls without Close
// are rejected so device lifecycle bugs fail loudly.
func (c *Connector) Connect(ctx context.Context) error {
	c.mu.Lock()
	if c.connected {
		c.mu.Unlock()
		return fmt.Errorf("mock connector for %q is already connected", c.opts.DeviceName)
	}
	tickCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.connected = true
	c.mu.Unlock()

	c.wg.Add(1)
	go c.loop(tickCtx)
	return nil
}

// Read returns the latest cached value for a resource.
func (c *Connector) Read(_ context.Context, resource string) (robot.Reading, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reading, ok := c.last[resource]
	if !ok {
		return robot.Reading{}, fmt.Errorf("mock connector has no reading for resource %q yet", resource)
	}
	return reading, nil
}

// Write accepts commands on ResourceCommand and records them as the latest
// ResourceLastCommand value. Other resources are read-only.
func (c *Connector) Write(_ context.Context, cmd robot.Command) error {
	if cmd.Resource != ResourceCommand {
		return fmt.Errorf("mock connector resource %q is read-only", cmd.Resource)
	}
	c.store(robot.Reading{
		Resource:  ResourceLastCommand,
		ValueType: robot.ValueTypeString,
		Value:     cmd.Payload,
		Origin:    time.Now().UnixNano(),
	})
	if c.opts.Logger != nil {
		c.opts.Logger.Debugf("mock robot %q accepted command: %s", c.opts.DeviceName, cmd.Payload)
	}
	return nil
}

// Close stops the ticker and waits for it to drain. It is idempotent.
func (c *Connector) Close() error {
	c.mu.Lock()
	if !c.connected {
		c.mu.Unlock()
		return nil
	}
	cancel := c.cancel
	c.connected = false
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
	return nil
}

// loop emits one deterministic telemetry batch per tick until Close.
func (c *Connector) loop(ctx context.Context) {
	defer c.wg.Done()
	ticker := time.NewTicker(c.period)
	defer ticker.Stop()

	tick := int64(0)
	for {
		c.emitBatch(tick)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick++
		}
	}
}

// emitBatch builds one telemetry batch, caches every reading, and forwards it
// through the optional Emit callback.
func (c *Connector) emitBatch(tick int64) {
	origin := time.Now().UnixNano()
	battery := int32(70 + tick%31)
	readings := []robot.Reading{
		{Resource: ResourceConnected, ValueType: robot.ValueTypeBool, Value: true, Origin: origin},
		{Resource: ResourceBatteryPercent, ValueType: robot.ValueTypeInt32, Value: battery, Origin: origin},
		{Resource: ResourceState, ValueType: robot.ValueTypeString, Value: stateRunning, Origin: origin},
		{Resource: ResourcePoseJSON, ValueType: robot.ValueTypeString, Value: fmt.Sprintf(`{"x":%d,"y":0,"theta":0}`, tick), Origin: origin},
	}
	for _, reading := range readings {
		c.store(reading)
	}
	if c.opts.Emit != nil {
		c.opts.Emit(c.opts.DeviceName, readings)
	}
}

// store caches one reading under its resource name.
func (c *Connector) store(reading robot.Reading) {
	c.mu.Lock()
	c.last[reading.Resource] = reading
	c.mu.Unlock()
}

// toInt64 accepts the scalar shapes YAML/JSON protocol properties can take
// (int, int64, float64, or a decimal string).
func toInt64(value any) (int64, error) {
	switch v := value.(type) {
	case int:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case int64:
		return v, nil
	case float64:
		return int64(v), nil
	case string:
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid integer %q", v)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("unsupported integer type %T", value)
	}
}
