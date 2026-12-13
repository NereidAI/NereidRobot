// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package demoline is the L1 extension demo: a new in-process transport
// connector implementing robot.Connector for a trivial line-oriented text
// protocol ("<Resource>=<value>\n"). It shows the complete shape a real new
// transport (for example the Lite3 UDP connector in WP-12) must have without
// requiring any network access: the transport streams are injected as
// io.Reader/io.Writer, so the demo and its tests stay hardware-free.
//
// Wiring it into the service is one registration line in the driver, the
// same shape mock.Register and zenoh.Register use today:
//
//	registry.Register(demoline.Kind, demoline.NewFactory(reader, writer))
package demoline

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// Kind is the Robot.Kind protocol-property selector selecting this demo
// transport.
const Kind = "demoline"

// Connector speaks the demo line protocol over one injected read stream and
// one write stream. One instance serves exactly one EdgeX device, matching
// the single-device lifetime contract of robot.Connector.
type Connector struct {
	opts robot.Options
	in   io.Reader
	out  io.Writer

	mu      sync.Mutex
	last    map[string]robot.Reading
	closed  bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	writeMu sync.Mutex
}

// NewFactory returns a robot.Factory bound to fixed transport streams. A real
// connector opens its socket inside Connect using protocol properties such as
// an Endpoint key instead of receiving streams here; the injection keeps this
// demo deterministic and network-free.
func NewFactory(in io.Reader, out io.Writer) robot.Factory {
	return func(_ map[string]any, opts robot.Options) (robot.Connector, error) {
		if in == nil || out == nil {
			return nil, fmt.Errorf("demoline: transport streams are required")
		}
		return &Connector{
			opts: opts,
			in:   in,
			out:  out,
			last: make(map[string]robot.Reading),
		}, nil
	}
}

// Kind reports the registry selector.
func (c *Connector) Kind() string { return Kind }

// Connect starts the line reader goroutine. Frames arrive as
// "<Resource>=<value>"; numeric values surface as Int32, everything else as
// String, mirroring the widening convention of the production codecs.
func (c *Connector) Connect(_ context.Context) error {
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.wg.Add(1)
	go c.consume(ctx)
	return nil
}

func (c *Connector) consume(ctx context.Context) {
	defer c.wg.Done()
	scanner := bufio.NewScanner(c.in)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		resource, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		reading := robot.Reading{
			Resource: strings.TrimSpace(resource),
			Origin:   time.Now().UnixNano(),
		}
		if number, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32); err == nil {
			reading.ValueType = robot.ValueTypeInt32
			reading.Value = int32(number)
		} else {
			reading.ValueType = robot.ValueTypeString
			reading.Value = raw
		}
		c.store(reading)
		if c.opts.Emit != nil {
			c.opts.Emit(c.opts.DeviceName, []robot.Reading{reading})
		}
	}
}

// Read returns the latest cached value for one resource.
func (c *Connector) Read(_ context.Context, resource string) (robot.Reading, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reading, ok := c.last[resource]
	if !ok {
		return robot.Reading{}, fmt.Errorf("demoline connector has no reading for resource %q yet", resource)
	}
	return reading, nil
}

// Write encodes one command as a line on the outbound stream. A real
// transport would build its native frame or CDR payload here instead.
func (c *Connector) Write(_ context.Context, cmd robot.Command) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := fmt.Fprintf(c.out, "%s=%s\n", cmd.Resource, cmd.Payload); err != nil {
		return fmt.Errorf("demoline write: %w", err)
	}
	return nil
}

// Close stops the reader and is idempotent and safe on an unconnected
// connector, as required by the Connector contract. When the input stream can
// be closed (pipes and real sockets), closing it unblocks the reader so the
// goroutine exits without a context-aware Read.
func (c *Connector) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	cancel := c.cancel
	in := c.in
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if closer, ok := in.(io.Closer); ok {
		_ = closer.Close()
	}
	c.wg.Wait()
	return nil
}

func (c *Connector) store(reading robot.Reading) {
	c.mu.Lock()
	c.last[reading.Resource] = reading
	c.mu.Unlock()
}
