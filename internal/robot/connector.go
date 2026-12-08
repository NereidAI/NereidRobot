// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package robot defines the transport-neutral boundary between the EdgeX
// protocol driver and the concrete robot transports (in-process mock today;
// Zenoh/ROS 2 bridge and other families later). The driver depends only on
// the Connector interface and the Registry; transport-specific clients must
// never leak into internal/driver.
package robot

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// ErrUnknownKind is returned when no factory is registered for the requested
// Robot.Kind protocol property.
var ErrUnknownKind = errors.New("unknown robot connector kind")

// Connector is the transport-neutral session for one admitted EdgeX robot
// device. Implementations are expected to be single-device scoped: the
// driver creates one Connector per device and serializes its lifecycle.
type Connector interface {
	// Kind reports the registry selector the connector was built from.
	Kind() string
	// Connect opens the transport session and starts asynchronous telemetry
	// delivery through Options.Emit when the connector supports streaming.
	Connect(ctx context.Context) error
	// Read returns the latest known value of one device resource. Connectors
	// without a cached value return an error rather than blocking.
	Read(ctx context.Context, resource string) (Reading, error)
	// Write dispatches one actuation command mapped onto the robot's native
	// service, action, or topic mechanism.
	Write(ctx context.Context, cmd Command) error
	// Close releases every transport resource and stops background
	// goroutines. It must be idempotent and safe to call on an unconnected
	// connector.
	Close() error
}

// Factory builds a Connector from one EdgeX device's Robot protocol
// properties. Factories validate their own property schema and return an
// error before any network resource is opened when validation fails.
type Factory func(props map[string]any, opts Options) (Connector, error)

// Registry maps Robot.Kind selector values to connector factories. It is
// safe for concurrent use after the initial driver registration phase.
type Registry struct {
	mu        sync.RWMutex
	factories map[string]Factory
}

// NewRegistry returns an empty connector registry.
func NewRegistry() *Registry {
	return &Registry{factories: make(map[string]Factory)}
}

// Register adds a factory under the given kind selector. Registering an empty
// kind or replacing an existing registration is rejected so transport
// conflicts surface at startup instead of silently overriding one vendor
// connector with another.
func (r *Registry) Register(kind string, factory Factory) error {
	if kind == "" {
		return errors.New("robot connector kind must not be empty")
	}
	if factory == nil {
		return fmt.Errorf("robot connector factory for %q must not be nil", kind)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.factories[kind]; exists {
		return fmt.Errorf("robot connector kind %q is already registered", kind)
	}
	r.factories[kind] = factory
	return nil
}

// New builds the connector selected by the device protocol properties. An
// absent Kind selector defaults to the mock transport so provisioning files
// and test devices work without external processes.
func (r *Registry) New(props map[string]any, opts Options) (Connector, error) {
	kind := KindFromProps(props)
	r.mu.RLock()
	factory, ok := r.factories[kind]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	return factory(props, opts)
}

// Has reports whether a factory is registered for kind.
func (r *Registry) Has(kind string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.factories[kind]
	return ok
}

// KindFromProps extracts the transport selector from Robot protocol
// properties, defaulting to KindMock when the key is absent or empty.
func KindFromProps(props map[string]any) string {
	if props != nil {
		if raw, ok := props[PropertyKind]; ok {
			if kind, ok := raw.(string); ok && kind != "" {
				return kind
			}
		}
	}
	return KindMock
}
