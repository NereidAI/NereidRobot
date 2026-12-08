// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package config defines the service-specific Robot custom configuration
// section. The EdgeX SDK loads it from the Robot top-level key in
// configuration.yaml and pushes live updates through Keeper.
package config

import "errors"

// ServiceConfig is the root object handed to the SDK custom config loader.
// The SDK decodes the Robot section into this struct; no other top-level key
// is owned by this service.
type ServiceConfig struct {
	// Robot carries all service-specific settings.
	Robot RobotConfig `json:"Robot" yaml:"Robot"`
}

// UpdateFromRaw replaces the configuration from the decoded form emitted by
// Keeper. The SDK UpdatableConfig contract requires this method on the object
// passed to LoadCustomConfig.
func (c *ServiceConfig) UpdateFromRaw(rawConfig any) bool {
	next, ok := rawConfig.(*ServiceConfig)
	if !ok {
		return false
	}
	*c = *next
	return true
}

// UpdateFromRaw satisfies UpdatableConfig on the watch target handed to
// ListenForCustomConfigChanges.
func (c *RobotConfig) UpdateFromRaw(rawConfig any) bool {
	next, ok := rawConfig.(*RobotConfig)
	if !ok {
		return false
	}
	*c = *next
	return true
}

// RobotConfig holds transport-neutral service settings. Transport-specific
// connection parameters stay on each device's Robot protocol properties so
// one service can admit robots from different vendors at the same time.
type RobotConfig struct {
	// Limits bounds resource consumption across all admitted devices.
	Limits LimitsConfig `json:"Limits" yaml:"Limits"`
}

// LimitsConfig defines service-wide resource limits. A zero MaxDevices value
// disables the limit; a negative value is rejected at load and update time.
type LimitsConfig struct {
	// MaxDevices caps the number of simultaneously admitted robot devices.
	MaxDevices int `json:"MaxDevices" yaml:"MaxDevices"`
}

// New returns the service configuration defaults.
func New() RobotConfig {
	return RobotConfig{
		Limits: LimitsConfig{
			MaxDevices: 64,
		},
	}
}

// Validate checks the configuration at initial load and before every live
// update is applied. Returning an error from an update makes the SDK keep the
// previously accepted configuration.
func (c RobotConfig) Validate() error {
	if c.Limits.MaxDevices < 0 {
		return errors.New("Robot.Limits.MaxDevices must be >= 0 (0 disables the limit)")
	}
	return nil
}
