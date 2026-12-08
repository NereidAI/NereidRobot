// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package robot

// Neutral value type names shared by every connector. They intentionally
// match the EdgeX core-contracts ValueType string values so the driver can
// map them one-to-one, but this package must not import EdgeX modules: the
// connector boundary stays transport- and framework-neutral.
const (
	ValueTypeString  = "String"
	ValueTypeBool    = "Bool"
	ValueTypeInt32   = "Int32"
	ValueTypeInt64   = "Int64"
	ValueTypeFloat64 = "Float64"
	ValueTypeBinary  = "Binary"
)

// PropertyKind is the Robot protocol-properties key selecting the connector
// factory for one EdgeX device. An absent value defaults to KindMock.
const PropertyKind = "Kind"

// Transport selector constants. KindMock is the in-process connector for
// tests and local development; KindZenoh is the primary production transport
// (zenoh-plugin-ros2dds on the robot, pure-Go Zenoh client in
// internal/robot/zenoh, see ADR-004). Both register their factories in the
// driver's Initialize.
const (
	KindMock  = "mock"
	KindZenoh = "zenoh"
)

// Reading is one transport-neutral telemetry sample mapped from a robot data
// source (a ROS 2 topic in production connectors). Resource must match an
// EdgeX device resource name in the device profile.
type Reading struct {
	// Resource is the EdgeX device resource name the reading is emitted as.
	Resource string
	// ValueType is one of the ValueType* constants in this package.
	ValueType string
	// Value carries the payload in the matching Go type (int32, bool, ...).
	Value any
	// Origin is the sample time as Unix nanoseconds; zero lets the SDK stamp
	// arrival time.
	Origin int64
}

// Command is one transport-neutral actuation request mapped onto a ROS 2
// service call, action goal, or topic publish by the concrete connector.
type Command struct {
	// Resource is the writable EdgeX device resource the command targets.
	Resource string
	// Payload is the raw command payload, typically a JSON document. The
	// connector owns schema validation for its robot family.
	Payload string
}

// Logger is the minimal logging surface connectors depend on. The EdgeX
// LoggingClient satisfies it structurally, so connectors never import the
// EdgeX logger package directly.
type Logger interface {
	Debugf(format string, args ...any)
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
	Errorf(format string, args ...any)
}

// Options carries service-level dependencies shared with every connector
// instance. A connector must keep working when Emit is nil (synchronous
// polling mode without async telemetry).
type Options struct {
	// DeviceName identifies the EdgeX device the connector serves.
	DeviceName string
	// Emit receives asynchronous telemetry batches. It is invoked from the
	// connector's own goroutine and must be safe for concurrent use; it must
	// not block on the connector's shutdown path.
	Emit func(device string, readings []Reading)
	// Logger is the service logger, never nil in production.
	Logger Logger
}
