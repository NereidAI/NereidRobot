// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// Robot protocol property keys for Kind: zenoh devices.
const (
	// PropertyEndpoint is the Zenoh locator of the bridge, for example
	// tcp/zenoh-bridge:7447 where "zenoh-bridge" is the host-gateway alias
	// declared in compose.yaml. A raw IP works but is discouraged.
	PropertyEndpoint = "Endpoint"
	// PropertyNamespace is the bridge's exported key prefix (bot1 when the
	// bridge runs with namespace /bot1). Optional; empty means no prefix.
	PropertyNamespace = "Namespace"
	// PropertySubscriptions lists telemetry mappings. Each entry maps one
	// Zenoh topic suffix onto an EdgeX device resource.
	PropertySubscriptions = "Subscriptions"
	// PropertyWrites lists command mappings. Each entry maps one writable
	// EdgeX resource onto a Zenoh topic suffix.
	PropertyWrites = "Writes"

	subPropertyTopic         = "Topic"
	subPropertyResource      = "Resource"
	subPropertyType          = "Type"
	subPropertyMinIntervalMs = "MinIntervalMs"
	subPropertyMinDelta      = "MinDelta"
)

// Read codec names. They name the ROS 2 message type carried on a Zenoh key,
// not the EdgeX value type, because one message (for example Odometry) can
// reduce into a String resource.
const (
	codecString         = "string"          // std_msgs/String -> String
	codecBool           = "bool"            // std_msgs/Bool -> Bool
	codecInt8           = "int8"            // std_msgs/Int8 -> Int32 (widened)
	codecUInt8          = "uint8"           // std_msgs/UInt8 -> Int32 (widened)
	codecInt16          = "int16"           // std_msgs/Int16 -> Int32 (widened)
	codecUInt16         = "uint16"          // std_msgs/UInt16 -> Int32 (widened)
	codecInt32          = "int32"           // std_msgs/Int32 -> Int32
	codecFloat32        = "float32"         // std_msgs/Float32 -> Float64 (widened)
	codecFloat64        = "float64"         // std_msgs/Float64 -> Float64
	codecOdometry       = "odometry"        // nav_msgs/Odometry -> PoseJSON string
	codecImu            = "imu"             // sensor_msgs/Imu -> JSON string
	codecRange          = "range"           // sensor_msgs/Range -> JSON string
	codecJoint          = "jointstate"      // sensor_msgs/JointState -> JSON string
	codecAssetReference = "asset_reference" // std_msgs/String -> ADR-0002 reference
)

// Write codec names. Scalar names intentionally reuse the read codec words;
// the two registries are separate maps.
const (
	writeCodecTwist   = "twist"   // JSON twistCommand -> geometry_msgs/Twist
	writeCodecString  = "string"  // raw payload -> std_msgs/String
	writeCodecBool    = "bool"    // boolean string -> std_msgs/Bool
	writeCodecInt32   = "int32"   // signed 32-bit integer string -> std_msgs/Int32
	writeCodecTrigger = "trigger" // std_srvs/Trigger -> std_msgs/Bool
)

// subscription is one validated telemetry mapping.
type subscription struct {
	// keyExpr is the full Zenoh key expression including the namespace.
	keyExpr string
	// topic is the namespace-relative suffix, kept for diagnostics.
	topic    string
	resource string
	codec    string
	// minInterval zero means every sample is emitted. When positive, samples
	// arriving sooner after the last emitted one only refresh the cache.
	minInterval time.Duration
	// minDelta zero means value-change filtering is disabled. For numeric
	// resources it is the absolute change; for odometry it applies to planar
	// distance (metres) and yaw (radians) independently; booleans/strings
	// compare by inequality.
	minDelta float64
}

// writeMapping is one validated command mapping.
type writeMapping struct {
	resource string
	// keyExpr is the full Zenoh key expression published on Write.
	keyExpr string
	codec   string
	timeout time.Duration
}

// connectorConfig is the parsed, validated protocol-property schema.
type connectorConfig struct {
	endpoint      string
	namespace     string
	subscriptions []subscription
	writes        map[string]writeMapping
	actions       map[string]actionMapping
}

// parseConfig validates one device's Robot protocol properties before any
// network resource is opened, matching the registered Factory contract.
func parseConfig(props map[string]any) (connectorConfig, error) {
	cfg := connectorConfig{
		writes:  make(map[string]writeMapping),
		actions: make(map[string]actionMapping),
	}

	endpoint, _ := props[PropertyEndpoint].(string)
	cfg.endpoint = strings.TrimSpace(endpoint)
	if cfg.endpoint == "" {
		return cfg, fmt.Errorf("zenoh %s must be a non-empty locator, for example tcp/zenoh-bridge:7447", PropertyEndpoint)
	}

	if raw, ok := props[PropertyNamespace].(string); ok {
		cfg.namespace = normalizeKey(raw)
	}

	rawSubs, err := coerceList(props[PropertySubscriptions])
	if err != nil {
		return cfg, fmt.Errorf("zenoh %s %w", PropertySubscriptions, err)
	}
	resources := make(map[string]struct{})
	for i, item := range rawSubs {
		entry, ok := item.(map[string]any)
		if !ok {
			return cfg, fmt.Errorf("zenoh %s[%d] must be a mapping", PropertySubscriptions, i)
		}
		sub, err := parseSubscription(entry, cfg.namespace)
		if err != nil {
			return cfg, fmt.Errorf("zenoh %s[%d]: %w", PropertySubscriptions, i, err)
		}
		if _, dup := resources[sub.resource]; dup {
			return cfg, fmt.Errorf("zenoh %s: resource %q is mapped more than once", PropertySubscriptions, sub.resource)
		}
		resources[sub.resource] = struct{}{}
		cfg.subscriptions = append(cfg.subscriptions, sub)
	}

	if rawWrites, present := props[PropertyWrites]; present {
		writeList, err := coerceList(rawWrites)
		if err != nil {
			return cfg, fmt.Errorf("zenoh %s %w", PropertyWrites, err)
		}
		for i, item := range writeList {
			entry, ok := item.(map[string]any)
			if !ok {
				return cfg, fmt.Errorf("zenoh %s[%d] must be a mapping", PropertyWrites, i)
			}
			mapping, err := parseWrite(entry, cfg.namespace)
			if err != nil {
				return cfg, fmt.Errorf("zenoh %s[%d]: %w", PropertyWrites, i, err)
			}
			if _, dup := cfg.writes[mapping.resource]; dup {
				return cfg, fmt.Errorf("zenoh %s: resource %q is mapped more than once", PropertyWrites, mapping.resource)
			}
			cfg.writes[mapping.resource] = mapping
		}
	}

	if rawActions, present := props[PropertyActions]; present {
		actionList, err := coerceList(rawActions)
		if err != nil {
			return cfg, fmt.Errorf("zenoh %s %w", PropertyActions, err)
		}
		for i, item := range actionList {
			entry, ok := item.(map[string]any)
			if !ok {
				return cfg, fmt.Errorf("zenoh %s[%d] must be a mapping", PropertyActions, i)
			}
			mapping, err := parseAction(entry, cfg.namespace)
			if err != nil {
				return cfg, fmt.Errorf("zenoh %s[%d]: %w", PropertyActions, i, err)
			}
			if _, dup := cfg.actions[mapping.name]; dup {
				return cfg, fmt.Errorf("zenoh %s: action %q is mapped more than once", PropertyActions, mapping.name)
			}
			if mapping.navigation {
				for _, existing := range cfg.actions {
					if existing.navigation {
						return cfg, fmt.Errorf("zenoh %s: exactly one action may set %s", PropertyActions, actionPropertyNavigation)
					}
				}
			}
			cfg.actions[mapping.name] = mapping
		}
	}
	return cfg, nil
}

// coerceList accepts a protocol-property value already decoded as a list, or
// a JSON array encoded as a string. The second form is needed because the
// EdgeX UI and northbound provisioning forms only accept text for protocol
// properties, so nested arrays arrive stringified instead of as []any.
func coerceList(raw any) ([]any, error) {
	switch value := raw.(type) {
	case []any:
		return value, nil
	case string:
		var list []any
		if err := json.Unmarshal([]byte(strings.TrimSpace(value)), &list); err != nil {
			return nil, fmt.Errorf("must be a list or a JSON-encoded array string: %w", err)
		}
		return list, nil
	case nil:
		return nil, fmt.Errorf("is required but missing")
	default:
		return nil, fmt.Errorf("must be a list, got %T", raw)
	}
}

func parseSubscription(entry map[string]any, namespace string) (subscription, error) {
	topic, _ := entry[subPropertyTopic].(string)
	resource, _ := entry[subPropertyResource].(string)
	codec, _ := entry[subPropertyType].(string)
	topic = strings.TrimSpace(topic)
	resource = strings.TrimSpace(resource)
	codec = strings.TrimSpace(codec)
	if topic == "" || resource == "" || codec == "" {
		return subscription{}, fmt.Errorf("%s, %s and %s are all required", subPropertyTopic, subPropertyResource, subPropertyType)
	}
	if !knownReadCodec(codec) {
		return subscription{}, fmt.Errorf("unknown read codec %q (supported: %s)", codec, strings.Join(readCodecNames(), ", "))
	}
	intervalMs, err := nonNegativeInt(entry[subPropertyMinIntervalMs], subPropertyMinIntervalMs)
	if err != nil {
		return subscription{}, err
	}
	minDelta, err := nonNegativeFloat(entry[subPropertyMinDelta], subPropertyMinDelta)
	if err != nil {
		return subscription{}, err
	}
	return subscription{
		keyExpr:     joinKey(namespace, topic),
		topic:       normalizeKey(topic),
		resource:    resource,
		codec:       codec,
		minInterval: time.Duration(intervalMs) * time.Millisecond,
		minDelta:    minDelta,
	}, nil
}

// nonNegativeInt accepts JSON numbers (float64 after decoding), integer
// types, and numeric strings used by the EdgeX UI property forms.
func nonNegativeInt(raw any, name string) (int64, error) {
	if raw == nil {
		return 0, nil
	}
	value, err := toFloat64(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be a non-negative integer: %w", name, err)
	}
	if value < 0 || value != float64(int64(value)) {
		return 0, fmt.Errorf("%s must be a non-negative integer, got %v", name, raw)
	}
	return int64(value), nil
}

// nonNegativeFloat accepts the same shapes as nonNegativeInt plus fractions.
func nonNegativeFloat(raw any, name string) (float64, error) {
	if raw == nil {
		return 0, nil
	}
	value, err := toFloat64(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be a non-negative number: %w", name, err)
	}
	if value < 0 {
		return 0, fmt.Errorf("%s must be non-negative, got %v", name, raw)
	}
	return value, nil
}

func toFloat64(raw any) (float64, error) {
	switch v := raw.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, fmt.Errorf("not numeric: %q", v)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("unsupported type %T", raw)
	}
}

func parseWrite(entry map[string]any, namespace string) (writeMapping, error) {
	topic, _ := entry[subPropertyTopic].(string)
	resource, _ := entry[subPropertyResource].(string)
	codec, _ := entry[subPropertyType].(string)
	topic = strings.TrimSpace(topic)
	resource = strings.TrimSpace(resource)
	codec = strings.TrimSpace(codec)
	if topic == "" || resource == "" || codec == "" {
		return writeMapping{}, fmt.Errorf("%s, %s and %s are all required", subPropertyTopic, subPropertyResource, subPropertyType)
	}
	if !knownWriteCodec(codec) {
		return writeMapping{}, fmt.Errorf("unknown write codec %q (supported: %s)", codec, strings.Join(writeCodecNames(), ", "))
	}
	return writeMapping{
		resource: resource,
		keyExpr:  joinKey(namespace, topic),
		codec:    codec,
	}, nil
}

// readCodecFor binds a codec name to its EdgeX value type and decoder.
type readCodec struct {
	valueType string
	decode    func([]byte) (any, error)
}

func readCodecs() map[string]readCodec {
	return map[string]readCodec{
		codecString:         {robot.ValueTypeString, func(b []byte) (any, error) { return decodeString(b) }},
		codecBool:           {robot.ValueTypeBool, decodeBool},
		codecInt8:           {robot.ValueTypeInt32, decodeInt8},
		codecUInt8:          {robot.ValueTypeInt32, decodeUInt8},
		codecInt16:          {robot.ValueTypeInt32, decodeInt16},
		codecUInt16:         {robot.ValueTypeInt32, decodeUInt16},
		codecInt32:          {robot.ValueTypeInt32, decodeInt32},
		codecFloat32:        {robot.ValueTypeFloat64, decodeFloat32},
		codecFloat64:        {robot.ValueTypeFloat64, decodeFloat64},
		codecOdometry:       {robot.ValueTypeString, decodeOdometryJSON},
		codecImu:            {robot.ValueTypeString, decodeImu},
		codecRange:          {robot.ValueTypeString, decodeRange},
		codecJoint:          {robot.ValueTypeString, decodeJointState},
		codecAssetReference: {robot.ValueTypeString, decodeAssetReference},
	}
}

func knownReadCodec(name string) bool {
	_, ok := readCodecs()[name]
	return ok
}

// KnownReadCodec reports whether name is a registered telemetry read codec.
// It is exported so offline provisioning conformance checks validate vendor
// templates against the same codec registry the connector uses at runtime.
func KnownReadCodec(name string) bool {
	return knownReadCodec(name)
}

func writeCodecNames() []string {
	return []string{writeCodecTwist, writeCodecString, writeCodecBool, writeCodecInt32, writeCodecTrigger}
}

func knownWriteCodec(name string) bool {
	for _, candidate := range writeCodecNames() {
		if candidate == name {
			return true
		}
	}
	return false
}

// KnownWriteCodec reports whether name is a registered command write codec.
func KnownWriteCodec(name string) bool {
	return knownWriteCodec(name)
}

func readCodecNames() []string {
	return []string{
		codecString, codecBool,
		codecInt8, codecUInt8, codecInt16, codecUInt16, codecInt32,
		codecFloat32, codecFloat64, codecOdometry,
		codecImu, codecRange, codecJoint,
	}
}

// normalizeKey strips a single leading/trailing slash so "/bot1/" and
// "bot1" are equivalent in protocol properties.
func normalizeKey(key string) string {
	return strings.Trim(strings.TrimSpace(key), "/")
}

func joinKey(namespace, topic string) string {
	parts := make([]string, 0, 2)
	if namespace = normalizeKey(namespace); namespace != "" {
		parts = append(parts, namespace)
	}
	parts = append(parts, normalizeKey(topic))
	return strings.Join(parts, "/")
}
