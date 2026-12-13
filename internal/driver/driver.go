// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package driver implements the EdgeX v4 ProtocolDriver contract for the
// robot device service. One EdgeX device maps to one physical or simulated
// robot; the driver never talks to a transport directly. It builds a
// robot.Connector through the registry from the device's Robot protocol
// properties, caches the latest readings for synchronous GET commands, and
// streams telemetry through the SDK async channel.
package driver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/edgexfoundry/device-sdk-go/v4/pkg/interfaces"
	dsModels "github.com/edgexfoundry/device-sdk-go/v4/pkg/models"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/clients/logger"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/common"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/models"

	"github.com/edgexfoundry/device-robot/internal/config"
	"github.com/edgexfoundry/device-robot/internal/robot"
	"github.com/edgexfoundry/device-robot/internal/robot/mock"
	"github.com/edgexfoundry/device-robot/internal/robot/zenoh"
)

// ProtocolName is the protocol properties key every robot device uses. It
// deliberately contains no vendor or transport name.
const ProtocolName = "Robot"

// RobotDriver is the singleton ProtocolDriver handed to the SDK.
type RobotDriver struct {
	lc      logger.LoggingClient
	asyncCh chan<- *dsModels.AsyncValues
	sdk     interfaces.DeviceServiceSDK

	cfgMu sync.RWMutex
	cfg   config.RobotConfig

	registry *robot.Registry

	devMu   sync.Mutex
	devices map[string]*deviceRuntime
}

// deviceRuntime holds one admitted device's connector and its reading cache.
type deviceRuntime struct {
	connector robot.Connector

	mu   sync.RWMutex
	last map[string]robot.Reading
}

var (
	once     sync.Once
	instance *RobotDriver
)

// NewRobotDriver returns the singleton driver instance.
func NewRobotDriver() interfaces.ProtocolDriver {
	once.Do(func() {
		instance = &RobotDriver{}
	})
	return instance
}

// Initialize loads custom configuration, registers the built-in connector
// factories, and prepares the device table.
func (d *RobotDriver) Initialize(sdk interfaces.DeviceServiceSDK) error {
	d.sdk = sdk
	d.lc = sdk.LoggingClient()
	d.asyncCh = sdk.AsyncValuesChannel()
	d.devices = make(map[string]*deviceRuntime)

	customCfg := &config.ServiceConfig{Robot: config.New()}
	if err := sdk.LoadCustomConfig(customCfg, "Robot"); err != nil {
		return fmt.Errorf("load Robot custom config: %w", err)
	}
	if err := customCfg.Robot.Validate(); err != nil {
		return fmt.Errorf("invalid Robot custom config: %w", err)
	}
	d.cfg = customCfg.Robot

	// Keeper decodes updates into this private target; it is copied into
	// d.cfg under cfgMu so an update never rewrites the live config in place.
	watchTarget := &config.RobotConfig{}
	if err := sdk.ListenForCustomConfigChanges(watchTarget, "Robot", func(raw any) {
		next, ok := raw.(*config.RobotConfig)
		if !ok {
			d.lc.Error("Ignored invalid Robot configuration update")
			return
		}
		if err := next.Validate(); err != nil {
			d.lc.Errorf("Ignoring invalid Robot configuration update: %v", err)
			return
		}
		d.cfgMu.Lock()
		d.cfg = *next
		d.cfgMu.Unlock()
	}); err != nil {
		return fmt.Errorf("listen for Robot config changes: %w", err)
	}

	d.registry = robot.NewRegistry()
	if err := mock.Register(d.registry); err != nil {
		return fmt.Errorf("register mock connector: %w", err)
	}
	if err := zenoh.Register(d.registry); err != nil {
		return fmt.Errorf("register zenoh connector: %w", err)
	}
	// Additional transports register here the same way; the driver stays
	// transport-neutral and only imports factory registration entry points.

	d.lc.Info("RobotDriver.Initialize: robot connector registry initialized")
	return nil
}

// Start admits every provisioned device after SDK initialization.
func (d *RobotDriver) Start() error {
	d.devMu.Lock()
	defer d.devMu.Unlock()
	var admissionErrors []error
	for _, dev := range d.sdk.Devices() {
		if err := d.admitLocked(dev.Name, dev.Protocols[ProtocolName]); err != nil {
			admissionErrors = append(admissionErrors, fmt.Errorf("%s: %w", dev.Name, err))
			d.lc.Errorf("Device %s failed to start: %v", dev.Name, err)
		}
	}
	if len(admissionErrors) > 0 {
		return fmt.Errorf("%d robot device(s) failed configuration validation: %w",
			len(admissionErrors), errors.Join(admissionErrors...))
	}
	d.lc.Infof("RobotDriver.Start: started %d robot device(s)", len(d.devices))
	return nil
}

// Stop closes every connector and releases transport resources. It must stay
// safe on a partially initialized driver: the SDK invokes Stop when
// bootstrap fails before Initialize completes, in which case the logger and
// the device table do not exist yet.
func (d *RobotDriver) Stop(bool) error {
	if d.lc == nil {
		return nil
	}
	d.devMu.Lock()
	defer d.devMu.Unlock()
	for name, rt := range d.devices {
		if err := rt.connector.Close(); err != nil {
			d.lc.Errorf("Connector for %s failed to close cleanly: %v", name, err)
		}
	}
	d.devices = map[string]*deviceRuntime{}
	d.lc.Info("RobotDriver.Stop: all robot connectors stopped")
	return nil
}

// HandleReadCommands returns the latest cached readings. Continuous telemetry
// arrives through the SDK async channel; a GET never blocks on the transport.
func (d *RobotDriver) HandleReadCommands(deviceName string, _ map[string]models.ProtocolProperties, reqs []dsModels.CommandRequest) ([]*dsModels.CommandValue, error) {
	rt, err := d.getRuntime(deviceName)
	if err != nil {
		return nil, err
	}
	out := make([]*dsModels.CommandValue, 0, len(reqs))
	for _, req := range reqs {
		value := any(nil)
		rt.mu.RLock()
		reading, ok := rt.last[req.DeviceResourceName]
		rt.mu.RUnlock()
		if ok {
			value = reading.Value
		} else {
			value = emptyValue(req.Type)
		}
		cv, err := dsModels.NewCommandValue(req.DeviceResourceName, req.Type, normalizeValue(value, req.Type))
		if err != nil {
			return nil, fmt.Errorf("create reading %s: %w", req.DeviceResourceName, err)
		}
		out = append(out, cv)
	}
	return out, nil
}

// HandleWriteCommands forwards actuation writes to the device connector.
func (d *RobotDriver) HandleWriteCommands(deviceName string, _ map[string]models.ProtocolProperties, reqs []dsModels.CommandRequest, params []*dsModels.CommandValue) error {
	rt, err := d.getRuntime(deviceName)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for i, param := range params {
		if param == nil {
			continue
		}
		name := param.DeviceResourceName
		if i < len(reqs) {
			name = reqs[i].DeviceResourceName
		}
		payload, err := param.StringValue()
		if err != nil {
			return fmt.Errorf("device %s resource %s payload must be a string: %w", deviceName, name, err)
		}
		if isActionResource(name) {
			if err := d.handleActionWrite(ctx, rt, deviceName, name, payload); err != nil {
				return err
			}
			continue
		}
		if err := rt.connector.Write(ctx, robot.Command{Resource: name, Payload: payload}); err != nil {
			return fmt.Errorf("write %s on device %s: %w", name, deviceName, err)
		}
	}
	return nil
}

// AddDevice validates and admits a dynamically added device.
func (d *RobotDriver) AddDevice(deviceName string, protocols map[string]models.ProtocolProperties, _ models.AdminState) error {
	d.lc.Debugf("Robot device added: %s", deviceName)
	d.devMu.Lock()
	defer d.devMu.Unlock()
	return d.admitLocked(deviceName, protocols[ProtocolName])
}

// UpdateDevice rebuilds the connector when protocol properties change.
func (d *RobotDriver) UpdateDevice(deviceName string, protocols map[string]models.ProtocolProperties, _ models.AdminState) error {
	d.lc.Debugf("Robot device updated: %s", deviceName)
	d.devMu.Lock()
	defer d.devMu.Unlock()
	if old := d.devices[deviceName]; old != nil {
		if err := old.connector.Close(); err != nil {
			d.lc.Errorf("Stale connector for %s failed to close: %v", deviceName, err)
		}
		delete(d.devices, deviceName)
	}
	return d.admitLocked(deviceName, protocols[ProtocolName])
}

// RemoveDevice closes the connector and drops the device cache.
func (d *RobotDriver) RemoveDevice(deviceName string, _ map[string]models.ProtocolProperties) error {
	d.lc.Debugf("Robot device removed: %s", deviceName)
	d.devMu.Lock()
	defer d.devMu.Unlock()
	if rt := d.devices[deviceName]; rt != nil {
		if err := rt.connector.Close(); err != nil {
			d.lc.Errorf("Connector for %s failed to close: %v", deviceName, err)
		}
		delete(d.devices, deviceName)
	}
	return nil
}

// Discover is unused; robots are explicitly provisioned because transport
// endpoints and credentials are deployment-specific.
func (d *RobotDriver) Discover() error {
	return errors.New("driver's Discover function isn't implemented")
}

// ValidateDevice checks admission-time protocol properties without opening
// any transport resource.
func (d *RobotDriver) ValidateDevice(device models.Device) error {
	props, ok := device.Protocols[ProtocolName]
	if !ok {
		return errors.New("'" + ProtocolName + "' protocol properties not found for device " + device.Name)
	}
	connector, err := d.registry.New(props, robot.Options{DeviceName: device.Name, Logger: d.lc})
	if err != nil {
		return err
	}
	return connector.Close()
}

// currentConfig returns the accepted configuration snapshot.
func (d *RobotDriver) currentConfig() config.RobotConfig {
	d.cfgMu.RLock()
	defer d.cfgMu.RUnlock()
	return d.cfg
}

// admitLocked builds and connects one device. Callers must hold devMu.
func (d *RobotDriver) admitLocked(deviceName string, props map[string]any) error {
	if _, exists := d.devices[deviceName]; exists {
		return nil
	}
	cfg := d.currentConfig()
	if cfg.Limits.MaxDevices > 0 && len(d.devices) >= cfg.Limits.MaxDevices {
		return fmt.Errorf("maximum robot device count %d reached", cfg.Limits.MaxDevices)
	}
	connector, err := d.registry.New(props, robot.Options{
		DeviceName: deviceName,
		Logger:     d.lc,
		Emit:       d.emit,
	})
	if err != nil {
		return err
	}
	// Insert the runtime before Connect so telemetry emitted during
	// connection setup (for example the zenoh connector's initial Connected
	// transition) is cached and forwarded instead of being dropped. The
	// device map stays private to admitLocked callers under devMu.
	rt := &deviceRuntime{
		connector: connector,
		last:      make(map[string]robot.Reading),
	}
	d.devices[deviceName] = rt
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := connector.Connect(ctx); err != nil {
		_ = connector.Close()
		delete(d.devices, deviceName)
		return fmt.Errorf("connect %s transport: %w", robot.KindFromProps(props), err)
	}
	return nil
}

// getRuntime returns the admitted device runtime.
func (d *RobotDriver) getRuntime(name string) (*deviceRuntime, error) {
	d.devMu.Lock()
	defer d.devMu.Unlock()
	rt, ok := d.devices[name]
	if !ok {
		return nil, fmt.Errorf("robot device %q is not running", name)
	}
	return rt, nil
}

// emit caches incoming telemetry and forwards it through the SDK async
// channel. Readings absent from the device profile are skipped rather than
// failing the whole event; a full async buffer drops the batch after five
// seconds instead of blocking connector shutdown.
func (d *RobotDriver) emit(device string, readings []robot.Reading) {
	rt, ok := func() (*deviceRuntime, bool) {
		d.devMu.Lock()
		defer d.devMu.Unlock()
		rt, ok := d.devices[device]
		return rt, ok
	}()
	if !ok {
		return
	}
	values := make([]*dsModels.CommandValue, 0, len(readings))
	for _, reading := range readings {
		rt.mu.Lock()
		rt.last[reading.Resource] = reading
		rt.mu.Unlock()
		if d.sdk != nil {
			if _, ok := d.sdk.DeviceResource(device, reading.Resource); !ok {
				d.lc.Debugf("Skip reading %s for device %s: resource not in profile", reading.Resource, device)
				continue
			}
		}
		valueType, value, err := edgeValue(reading)
		if err != nil {
			d.lc.Errorf("Skip reading %s for %s: %v", reading.Resource, device, err)
			continue
		}
		cv, err := dsModels.NewCommandValueWithOrigin(reading.Resource, valueType, value, reading.Origin)
		if err != nil {
			d.lc.Errorf("Skip reading %s for %s: %v", reading.Resource, device, err)
			continue
		}
		values = append(values, cv)
	}
	if len(values) == 0 || d.asyncCh == nil {
		return
	}
	event := &dsModels.AsyncValues{
		DeviceName:    device,
		SourceName:    values[0].DeviceResourceName,
		CommandValues: values,
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case d.asyncCh <- event:
	case <-timer.C:
		d.lc.Errorf("Drop async readings for %s: SDK async buffer is full", device)
	}
}

// edgeValue maps a neutral robot reading onto the EdgeX value type constant
// and a normalized Go value accepted by NewCommandValueWithOrigin.
func edgeValue(r robot.Reading) (string, any, error) {
	switch r.ValueType {
	case robot.ValueTypeInt32:
		return common.ValueTypeInt32, toInt32(r.Value), nil
	case robot.ValueTypeInt64:
		return common.ValueTypeInt64, toInt64(r.Value), nil
	case robot.ValueTypeFloat64:
		return common.ValueTypeFloat64, toFloat64(r.Value), nil
	case robot.ValueTypeBool:
		return common.ValueTypeBool, toBool(r.Value), nil
	case robot.ValueTypeBinary:
		if b, ok := r.Value.([]byte); ok {
			return common.ValueTypeBinary, b, nil
		}
		return common.ValueTypeBinary, []byte{}, nil
	case robot.ValueTypeString, "":
		return common.ValueTypeString, fmt.Sprintf("%v", r.Value), nil
	default:
		return "", nil, fmt.Errorf("unsupported robot value type %q", r.ValueType)
	}
}

// emptyValue returns the zero value for an EdgeX value type.
func emptyValue(valueType string) any {
	switch valueType {
	case common.ValueTypeString:
		return ""
	case common.ValueTypeBool:
		return false
	case common.ValueTypeInt32:
		return int32(0)
	case common.ValueTypeInt64:
		return int64(0)
	case common.ValueTypeFloat64:
		return float64(0)
	case common.ValueTypeBinary:
		return []byte{}
	default:
		return ""
	}
}

// normalizeValue coerces cached values into the EdgeX profile-declared type.
func normalizeValue(v any, valueType string) any {
	switch valueType {
	case common.ValueTypeInt32:
		return toInt32(v)
	case common.ValueTypeInt64:
		return toInt64(v)
	case common.ValueTypeFloat64:
		return toFloat64(v)
	case common.ValueTypeBool:
		return toBool(v)
	case common.ValueTypeBinary:
		if b, ok := v.([]byte); ok {
			return b
		}
		return []byte{}
	default:
		return fmt.Sprintf("%v", v)
	}
}

// toInt32 converts numeric or string-shaped YAML values to int32.
func toInt32(v any) int32 {
	switch t := v.(type) {
	case int:
		return clampInt32(int64(t))
	case int32:
		return t
	case int64:
		return clampInt32(t)
	case float64:
		return clampInt32(int64(t))
	default:
		return 0
	}
}

// clampInt32 keeps out-of-range values inside the int32 bounds.
func clampInt32(v int64) int32 {
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	if v < math.MinInt32 {
		return math.MinInt32
	}
	return int32(v)
}

// toInt64 converts numeric shapes to int64.
func toInt64(v any) int64 {
	switch t := v.(type) {
	case int:
		return int64(t)
	case int32:
		return int64(t)
	case int64:
		return t
	case float64:
		return int64(t)
	default:
		return 0
	}
}

// toFloat64 converts numeric shapes to float64.
func toFloat64(v any) float64 {
	switch t := v.(type) {
	case float32:
		return float64(t)
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	default:
		return 0
	}
}

// toBool coerces bool-like values, defaulting to false.
func toBool(v any) bool {
	b, _ := v.(bool)
	return b
}
