// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package robot

import (
	"context"
	"fmt"
	"strings"

	"github.com/edgexfoundry/device-robot/internal/capability"
)

// PropertyKinematics selects the device kinematic envelope for canonical
// locomotion capabilities. Absent values default to differential so an
// unprofiled wheeled robot cannot silently receive lateral velocity.
const PropertyKinematics = "Kinematics"

// Kinematics selector values accepted on Robot protocol properties.
const (
	KinematicsDifferential = "differential"
	KinematicsHolonomic    = "holonomic"
)

// KinematicsFromProps validates the optional Kinematics property. An absent
// or empty value defaults to differential.
func KinematicsFromProps(props map[string]any) (string, error) {
	if props == nil {
		return KinematicsDifferential, nil
	}
	raw, ok := props[PropertyKinematics]
	if !ok || raw == nil {
		return KinematicsDifferential, nil
	}
	value, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string, got %T", PropertyKinematics, raw)
	}
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return KinematicsDifferential, nil
	}
	switch value {
	case KinematicsDifferential, KinematicsHolonomic:
		return value, nil
	default:
		return "", fmt.Errorf("%s must be %s or %s, got %q",
			PropertyKinematics, KinematicsDifferential, KinematicsHolonomic, value)
	}
}

// CapabilityProvider exposes the canonical capabilities a connector instance
// can actually serve. Devices omit unsupported capabilities rather than
// advertising a catalog entry with no backing mapping.
type CapabilityProvider interface {
	Capabilities() []capability.Descriptor
}

// NavigationGoalConnector is the canonical navigation capability extension of
// the generic action contract. It validates goal ownership inside the
// per-device connector instance so one robot cannot cancel or query another
// robot's goal. CancelNavigationGoal accepts an empty goalID to cancel the
// connector's active navigation goal and returns the resolved goal ID.
type NavigationGoalConnector interface {
	ActionConnector
	SendNavigationGoal(ctx context.Context, goal capability.NavigationGoal) (GoalHandle, error)
	GetNavigationGoalStatus(ctx context.Context, goalID string) (GoalResult, error)
	CancelNavigationGoal(ctx context.Context, goalID string) (string, error)
}

// NavigationActionMatcher reports whether an action mapping is bound to the
// canonical navigation.goal capability. The driver uses it to emit
// navigation.status for generic GoalQuery/GoalCancel calls that target a
// navigation action, without hard-coding device template action names.
type NavigationActionMatcher interface {
	IsNavigationAction(action string) bool
}
