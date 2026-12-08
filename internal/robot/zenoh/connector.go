// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package zenoh implements the robot.Connector contract against a
// zenoh-plugin-ros2dds bridge using a pure-Go Zenoh client (ADR-004). The
// package stays EdgeX-free: telemetry leaves as robot.Reading values and
// commands arrive as robot.Command, with all ROS 2 details (key names, CDR
// codecs) contained here.
package zenoh

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"

	tinyzenoh "github.com/shabunin/tiny-zenoh-go/zenoh"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// Watchdog cadence for bridge session state. The library retries the link
// in the background; this only observes the result and reports Connected.
const peerPollInterval = 2 * time.Second

// emittedReading pairs a forwarded reading's value with its emission time,
// so interval and delta filters share one comparison baseline.
type emittedReading struct {
	emittedAt time.Time
	value     any
}

// Profile resource names emitted by this connector. They match the
// nereid-robot-telemetry profile and the mock connector's contract.
const (
	resourceConnected   = "Connected"
	resourceLastCommand = "LastCommand"
)

// Connector is one device's Zenoh session. It is safe for concurrent use.
type Connector struct {
	kind   string
	cfg    connectorConfig
	opts   robot.Options
	codecs map[string]readCodec

	mu        sync.Mutex
	started   bool
	closed    bool
	last      map[string]robot.Reading
	connected bool
	// lastEmit records the last reading per resource forwarded through Emit,
	// used for MinIntervalMs throttling and MinDelta change filtering.
	lastEmit map[string]emittedReading

	session *tinyzenoh.Session
	subs    []*tinyzenoh.Subscriber

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewConnector is the registered robot.Factory; it validates properties
// without opening any network resource.
func NewConnector(props map[string]any, opts robot.Options) (robot.Connector, error) {
	cfg, err := parseConfig(props)
	if err != nil {
		return nil, err
	}
	return &Connector{
		kind:     robot.KindZenoh,
		cfg:      cfg,
		opts:     opts,
		codecs:   readCodecs(),
		last:     make(map[string]robot.Reading),
		lastEmit: make(map[string]emittedReading),
	}, nil
}

// Kind returns the registry selector.
func (c *Connector) Kind() string {
	return c.kind
}

// Connect opens the Zenoh session, declares every subscription, and starts
// the connection-state watchdog. A bridge that is temporarily unreachable
// does not fail admission: the library retries in the background and the
// watchdog reports the transition through the Connected resource.
func (c *Connector) Connect(ctx context.Context) error {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return fmt.Errorf("zenoh connector for %q is already connected", c.opts.DeviceName)
	}
	c.started = true
	c.mu.Unlock()

	session, err := tinyzenoh.Open(tinyzenoh.Config{
		Mode:     tinyzenoh.ModeClient,
		Connect:  []string{c.cfg.endpoint},
		Scouting: tinyzenoh.ScoutingConfig{Disable: true},
	})
	if err != nil {
		return fmt.Errorf("open zenoh session to %s: %w", c.cfg.endpoint, err)
	}
	c.session = session

	for i := range c.cfg.subscriptions {
		sub := c.cfg.subscriptions[i]
		declared, err := session.DeclareSubscriber(sub.keyExpr, c.handle)
		if err != nil {
			// Do not close the session here: the driver's failed-admission
			// path calls Close, which undeclares any partial subscriptions
			// and closes the session exactly once.
			return fmt.Errorf("declare subscriber %s: %w", sub.keyExpr, err)
		}
		c.subs = append(c.subs, declared)
		if c.opts.Logger != nil {
			c.opts.Logger.Infof("zenoh %q subscribed to %s as resource %s (%s)",
				c.opts.DeviceName, sub.keyExpr, sub.resource, sub.codec)
		}
	}

	watchCtx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.wg.Add(1)
	go c.watchPeers(watchCtx)

	// Connection state is reported exclusively by the watchdog goroutine
	// below. Never call Emit from this call stack: the driver admits devices
	// while holding its device lock, and Emit takes that same lock, so a
	// synchronous Emit here would self-deadlock. A bridge that is temporarily
	// unreachable keeps retrying in the background and flips Connected later.
	return nil
}

// handle is the Zenoh callback for every subscribed key.
func (c *Connector) handle(sample tinyzenoh.Sample) {
	sub, ok := c.subscriptionFor(sample.KeyExpr)
	if !ok {
		if c.opts.Logger != nil {
			c.opts.Logger.Debugf("zenoh %q ignored unbound key %s", c.opts.DeviceName, sample.KeyExpr)
		}
		return
	}
	codec, ok := c.codecs[sub.codec]
	if !ok {
		return
	}
	value, err := codec.decode(sample.Payload)
	if err != nil {
		if c.opts.Logger != nil {
			c.opts.Logger.Errorf("zenoh %q decode %s on %s failed: %v",
				c.opts.DeviceName, sub.codec, sample.KeyExpr, err)
		}
		return
	}
	reading := robot.Reading{
		Resource:  sub.resource,
		ValueType: codec.valueType,
		Value:     value,
		Origin:    time.Now().UnixNano(),
	}
	// The cache always tracks the newest sample so synchronous GETs stay
	// instant; forwarding to core-data is subject to the per-subscription
	// interval and delta filters.
	c.store(reading)
	if c.opts.Emit != nil && c.passesFilters(sub, reading, time.Now()) {
		c.opts.Emit(c.opts.DeviceName, []robot.Reading{reading})
	}
}

// passesFilters reports whether a reading must be forwarded through Emit.
// The first sample of each resource always passes. MinIntervalMs throttles
// the emission rate; MinDelta suppresses samples whose decoded value did not
// change enough. Both filters compare against the last *emitted* reading, so
// a long quiet period followed by a small change still emits once the
// interval elapsed.
func (c *Connector) passesFilters(sub subscription, reading robot.Reading, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	previous, hasPrevious := c.lastEmit[reading.Resource]
	if !hasPrevious {
		c.lastEmit[reading.Resource] = emittedReading{emittedAt: now, value: reading.Value}
		return true
	}
	if sub.minInterval > 0 && now.Sub(previous.emittedAt) < sub.minInterval {
		return false
	}
	if sub.minDelta > 0 && !deltaExceeds(sub, previous.value, reading.Value) {
		return false
	}
	c.lastEmit[reading.Resource] = emittedReading{emittedAt: now, value: reading.Value}
	return true
}

// deltaExceeds applies the MinDelta semantics of the resource codec.
func deltaExceeds(sub subscription, previous, current any) bool {
	if sub.codec == codecOdometry {
		return poseDeltaExceeds(previous, current, sub.minDelta)
	}
	switch prev := previous.(type) {
	case float64:
		cur, ok := current.(float64)
		return !ok || math.Abs(cur-prev) >= sub.minDelta
	case int32:
		cur, ok := current.(int32)
		return !ok || math.Abs(float64(cur-prev)) >= sub.minDelta
	case bool:
		cur, ok := current.(bool)
		return !ok || cur != prev
	case string:
		cur, ok := current.(string)
		return !ok || cur != prev
	default:
		return true
	}
}

// poseDeltaExceeds compares two PoseJSON documents and emits when either the
// planar position distance or the yaw change reaches the threshold.
func poseDeltaExceeds(previous, current any, minDelta float64) bool {
	var prevPose, curPose poseJSON
	prevText, ok := previous.(string)
	if !ok || json.Unmarshal([]byte(prevText), &prevPose) != nil {
		return true
	}
	curText, ok := current.(string)
	if !ok || json.Unmarshal([]byte(curText), &curPose) != nil {
		return true
	}
	return math.Hypot(curPose.X-prevPose.X, curPose.Y-prevPose.Y) >= minDelta ||
		math.Abs(curPose.Theta-prevPose.Theta) >= minDelta
}

// Read returns the latest cached value for one resource.
func (c *Connector) Read(_ context.Context, resource string) (robot.Reading, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reading, ok := c.last[resource]
	if !ok {
		return robot.Reading{}, fmt.Errorf("zenoh connector has no reading for resource %q yet", resource)
	}
	return reading, nil
}

// Write encodes one command and publishes it through the bridge.
func (c *Connector) Write(_ context.Context, cmd robot.Command) error {
	mapping, ok := c.cfg.writes[cmd.Resource]
	if !ok {
		return fmt.Errorf("zenoh resource %q is not writable", cmd.Resource)
	}
	var payload []byte
	switch mapping.codec {
	case writeCodecString:
		payload = encodeCDRString(cmd.Payload)
	case writeCodecTwist:
		var twist twistCommand
		if err := json.Unmarshal([]byte(cmd.Payload), &twist); err != nil {
			return fmt.Errorf("twist command on %s must be JSON: %w", mapping.keyExpr, err)
		}
		payload = encodeCDRTwist(twist)
	default:
		return fmt.Errorf("unsupported write codec %q", mapping.codec)
	}
	if err := c.session.Put(mapping.keyExpr, payload); err != nil {
		return fmt.Errorf("publish %s: %w", mapping.keyExpr, err)
	}
	c.recordCommand(cmd.Payload)
	if c.opts.Logger != nil {
		c.opts.Logger.Debugf("zenoh %q published command to %s", c.opts.DeviceName, mapping.keyExpr)
	}
	return nil
}

// recordCommand caches the accepted command locally and, when wired to the
// driver, emits it as a LastCommand reading so synchronous GETs and core-data
// see it. The driver's read cache is only populated through Emit, so writing
// to the connector-local cache alone is insufficient.
func (c *Connector) recordCommand(payload string) {
	reading := robot.Reading{
		Resource:  resourceLastCommand,
		ValueType: robot.ValueTypeString,
		Value:     payload,
		Origin:    time.Now().UnixNano(),
	}
	c.store(reading)
	if c.opts.Emit != nil {
		c.opts.Emit(c.opts.DeviceName, []robot.Reading{reading})
	}
}

// Close undeclares subscriptions, stops the watchdog, and closes the
// session. It is idempotent and safe on a never-connected connector.
func (c *Connector) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	cancel := c.cancel
	session := c.session
	subs := c.subs
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
	for _, sub := range subs {
		_ = sub.Undeclare()
	}
	if session != nil {
		return session.Close()
	}
	return nil
}

// watchPeers polls bridge reachability and emits Connected on transitions.
// It runs on its own goroutine so the Emit callback never executes on the
// driver's admission call stack (which holds the driver device lock).
func (c *Connector) watchPeers(ctx context.Context) {
	defer c.wg.Done()
	c.pollConnection() // report the initial state without waiting for a tick
	ticker := time.NewTicker(peerPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.pollConnection()
		}
	}
}

// pollConnection reports whether the bridge router is currently linked.
func (c *Connector) pollConnection() {
	c.mu.Lock()
	session := c.session
	c.mu.Unlock()
	if session == nil {
		return
	}
	// The ros2dds bridge runs as a Zenoh router with a listener, so
	// reachability is observed as a connected router, not a peer.
	c.setConnected(len(session.RoutersZID()) > 0)
}

func (c *Connector) setConnected(connected bool) {
	c.mu.Lock()
	if c.connected == connected {
		c.mu.Unlock()
		return
	}
	c.connected = connected
	c.mu.Unlock()

	reading := robot.Reading{
		Resource:  resourceConnected,
		ValueType: robot.ValueTypeBool,
		Value:     connected,
		Origin:    time.Now().UnixNano(),
	}
	c.store(reading)
	if c.opts.Emit != nil {
		c.opts.Emit(c.opts.DeviceName, []robot.Reading{reading})
	}
}

func (c *Connector) store(reading robot.Reading) {
	c.mu.Lock()
	c.last[reading.Resource] = reading
	c.mu.Unlock()
}

func (c *Connector) subscriptionFor(keyExpr string) (subscription, bool) {
	for _, sub := range c.cfg.subscriptions {
		if sub.keyExpr == keyExpr {
			return sub, true
		}
	}
	return subscription{}, false
}
