// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package driver

import (
	"testing"

	"github.com/edgexfoundry/go-mod-core-contracts/v4/clients/logger"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/common"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/models"

	"github.com/edgexfoundry/device-robot/internal/config"
	"github.com/edgexfoundry/device-robot/internal/robot"
	"github.com/edgexfoundry/device-robot/internal/robot/mock"
)

// newTestDriver builds a driver with an initialized connector registry but
// no SDK bootstrap, enough to exercise validation and value helpers.
func newTestDriver(t *testing.T) *RobotDriver {
	t.Helper()
	d := &RobotDriver{
		registry: robot.NewRegistry(),
		devices:  make(map[string]*deviceRuntime),
	}
	if err := mock.Register(d.registry); err != nil {
		t.Fatalf("register mock connector: %v", err)
	}
	return d
}

// TestValidateDevice covers admission-time protocol property validation.
func TestValidateDevice(t *testing.T) {
	t.Parallel()

	d := newTestDriver(t)

	missing := models.Device{
		Name:      "no-protocol",
		Protocols: map[string]models.ProtocolProperties{},
	}
	if err := d.ValidateDevice(missing); err == nil {
		t.Fatal("a device without Robot protocol properties must be rejected")
	}

	unknown := models.Device{
		Name: "unknown-transport",
		Protocols: map[string]models.ProtocolProperties{
			ProtocolName: {robot.PropertyKind: robot.KindZenoh},
		},
	}
	if err := d.ValidateDevice(unknown); err == nil {
		t.Fatal("an unregistered connector kind must be rejected")
	}

	invalid := models.Device{
		Name: "bad-mock",
		Protocols: map[string]models.ProtocolProperties{
			ProtocolName: {robot.PropertyKind: robot.KindMock, mock.PropertyPeriodMs: "soon"},
		},
	}
	if err := d.ValidateDevice(invalid); err == nil {
		t.Fatal("invalid mock properties must be rejected")
	}

	valid := models.Device{
		Name: "good-mock",
		Protocols: map[string]models.ProtocolProperties{
			ProtocolName: {robot.PropertyKind: robot.KindMock, mock.PropertyPeriodMs: "100"},
		},
	}
	if err := d.ValidateDevice(valid); err != nil {
		t.Fatalf("valid mock device must pass validation: %v", err)
	}

	defaulted := models.Device{
		Name: "default-kind",
		Protocols: map[string]models.ProtocolProperties{
			ProtocolName: {},
		},
	}
	if err := d.ValidateDevice(defaulted); err != nil {
		t.Fatalf("absent Kind must default to mock: %v", err)
	}
}

// TestStopBeforeInitialize reproduces the SDK invoking Stop after bootstrap
// failed before Initialize completed: without the nil guard the driver
// panicked on its missing logger instead of exiting cleanly.
func TestStopBeforeInitialize(t *testing.T) {
	t.Parallel()

	// Fully uninitialized driver, as left by a pre-Initialize bootstrap failure.
	if err := (&RobotDriver{}).Stop(false); err != nil {
		t.Fatalf("Stop on an uninitialized driver must be a no-op: %v", err)
	}

	// Partially initialized: logger present but the device table was never
	// allocated. Ranging over a nil map is legal; Stop must still succeed.
	partial := &RobotDriver{lc: logger.NewMockClient()}
	if err := partial.Stop(false); err != nil {
		t.Fatalf("Stop on a partially initialized driver must not fail: %v", err)
	}
}

// TestConfigValidate exercises the custom config acceptance rules.
func TestConfigValidate(t *testing.T) {
	t.Parallel()

	if err := config.New().Validate(); err != nil {
		t.Fatalf("default config must be valid: %v", err)
	}
	zero := config.RobotConfig{Limits: config.LimitsConfig{MaxDevices: 0}}
	if err := zero.Validate(); err != nil {
		t.Fatalf("zero limit (unlimited) must be valid: %v", err)
	}
	negative := config.RobotConfig{Limits: config.LimitsConfig{MaxDevices: -1}}
	if err := negative.Validate(); err == nil {
		t.Fatal("negative MaxDevices must be rejected")
	}
}

// TestNormalizeAndEmptyValues checks the EdgeX type coercion helpers used by
// the synchronous read path.
func TestNormalizeAndEmptyValues(t *testing.T) {
	t.Parallel()

	if got := normalizeValue(float64(41), common.ValueTypeInt32); got != int32(41) {
		t.Fatalf("normalize Int32 = %v, want int32(41)", got)
	}
	if got := normalizeValue(int(7), common.ValueTypeInt64); got != int64(7) {
		t.Fatalf("normalize Int64 = %v, want int64(7)", got)
	}
	if got := normalizeValue(int(2), common.ValueTypeFloat64); got != float64(2) {
		t.Fatalf("normalize Float64 = %v, want 2.0", got)
	}
	if got := normalizeValue(true, common.ValueTypeBool); got != true {
		t.Fatalf("normalize Bool = %v, want true", got)
	}
	if got := emptyValue(common.ValueTypeString); got != "" {
		t.Fatalf("empty String = %v, want empty string", got)
	}
	if got := emptyValue(common.ValueTypeBinary); len(got.([]byte)) != 0 {
		t.Fatal("empty Binary must be an empty byte slice")
	}
}

// TestEdgeValueMapping covers the neutral-to-EdgeX reading conversion used by
// the async emitter.
func TestEdgeValueMapping(t *testing.T) {
	t.Parallel()

	valueType, value, err := edgeValue(robot.Reading{ValueType: robot.ValueTypeInt32, Value: int64(99)})
	if err != nil {
		t.Fatalf("edgeValue Int32: %v", err)
	}
	if valueType != common.ValueTypeInt32 || value != int32(99) {
		t.Fatalf("edgeValue mapped to %q/%v", valueType, value)
	}
	if _, _, err := edgeValue(robot.Reading{ValueType: "bogus"}); err == nil {
		t.Fatal("an unsupported value type must be rejected")
	}
}
