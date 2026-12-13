// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package driver

import (
	"context"
	"encoding/json"
	"testing"

	dsModels "github.com/edgexfoundry/device-sdk-go/v4/pkg/models"
	"github.com/edgexfoundry/go-mod-core-contracts/v4/common"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

func admitMockDevice(t *testing.T, d *RobotDriver, name string) {
	t.Helper()
	if err := d.admitLocked(name, map[string]any{
		robot.PropertyKind: robot.KindMock,
	}); err != nil {
		t.Fatalf("admit %s: %v", name, err)
	}
}

func writeCommand(t *testing.T, d *RobotDriver, device, resource, payload string) error {
	t.Helper()
	req := dsModels.CommandRequest{DeviceResourceName: resource}
	cv, err := dsModels.NewCommandValue(resource, common.ValueTypeString, payload)
	if err != nil {
		t.Fatalf("NewCommandValue: %v", err)
	}
	return d.HandleWriteCommands(device, nil,
		[]dsModels.CommandRequest{req}, []*dsModels.CommandValue{cv})
}

func readGoalStatus(t *testing.T, d *RobotDriver, device string) goalStatusValue {
	t.Helper()
	req := dsModels.CommandRequest{
		DeviceResourceName: resourceGoalStatus,
		Type:               common.ValueTypeString,
	}
	values, err := d.HandleReadCommands(device, nil, []dsModels.CommandRequest{req})
	if err != nil {
		t.Fatalf("HandleReadCommands: %v", err)
	}
	text, err := values[0].StringValue()
	if err != nil {
		t.Fatalf("StringValue: %v", err)
	}
	var status goalStatusValue
	if err := json.Unmarshal([]byte(text), &status); err != nil {
		t.Fatalf("GoalStatus payload %q is not JSON: %v", text, err)
	}
	return status
}

func TestActionGoalWriteLifecycle(t *testing.T) {
	t.Parallel()

	d := newTestDriver(t)
	admitMockDevice(t, d, "mock-1")

	payload := `{"action":"demo_action","payload":""}`
	if err := writeCommand(t, d, "mock-1", resourceGoal, payload); err != nil {
		t.Fatalf("Goal write: %v", err)
	}
	status := readGoalStatus(t, d, "mock-1")
	if status.Action != "demo_action" || status.Status != string(robot.GoalStatusAccepted) || len(status.ID) != 32 {
		t.Fatalf("accepted status = %+v", status)
	}

	if err := writeCommand(t, d, "mock-1", resourceGoalQuery,
		`{"action":"demo_action","id":"`+status.ID+`"}`); err != nil {
		t.Fatalf("GoalQuery write: %v", err)
	}
	queried := readGoalStatus(t, d, "mock-1")
	if queried.Status != string(robot.GoalStatusSucceeded) {
		t.Fatalf("queried status = %q, want succeeded", queried.Status)
	}

	if err := writeCommand(t, d, "mock-1", resourceGoalCancel,
		`{"action":"demo_action","id":"`+status.ID+`"}`); err != nil {
		t.Fatalf("GoalCancel write: %v", err)
	}
	canceled := readGoalStatus(t, d, "mock-1")
	if canceled.Status != string(robot.GoalStatusCanceling) {
		t.Fatalf("cancel status = %q, want canceling", canceled.Status)
	}
}

func TestActionWriteRejectsBadEnvelope(t *testing.T) {
	t.Parallel()

	d := newTestDriver(t)
	admitMockDevice(t, d, "mock-2")

	if err := writeCommand(t, d, "mock-2", resourceGoal, "{not json"); err == nil {
		t.Fatal("malformed Goal envelope must be rejected")
	}
	if err := writeCommand(t, d, "mock-2", resourceGoal, `{"payload":"00"}`); err == nil {
		t.Fatal("Goal envelope without an action must be rejected")
	}
	if err := writeCommand(t, d, "mock-2", resourceGoalQuery, `{"action":"a"}`); err == nil {
		t.Fatal("GoalQuery without a goal id must be rejected")
	}
}

func TestActionWriteRequiresActionConnector(t *testing.T) {
	t.Parallel()

	d := newTestDriver(t)
	rt := &deviceRuntime{connector: &staticConnector{}, last: make(map[string]robot.Reading)}
	d.devices["static-1"] = rt

	err := writeCommand(t, d, "static-1", resourceGoal, `{"action":"a","payload":""}`)
	if err == nil {
		t.Fatal("a connector without ActionConnector must reject action writes")
	}
}

func TestPlainWriteStillRoutesToConnector(t *testing.T) {
	t.Parallel()

	d := newTestDriver(t)
	rt := &deviceRuntime{connector: &staticConnector{}, last: make(map[string]robot.Reading)}
	d.devices["static-2"] = rt

	if err := writeCommand(t, d, "static-2", "Command", "hello"); err != nil {
		t.Fatalf("plain write: %v", err)
	}
	if rt.connector.(*staticConnector).lastPayload != "hello" {
		t.Fatalf("connector received %q", rt.connector.(*staticConnector).lastPayload)
	}
}

// staticConnector is a minimal Connector without ActionConnector support.
type staticConnector struct {
	lastPayload string
}

func (s *staticConnector) Kind() string                  { return "static" }
func (s *staticConnector) Connect(context.Context) error { return nil }
func (s *staticConnector) Read(context.Context, string) (robot.Reading, error) {
	return robot.Reading{}, nil
}
func (s *staticConnector) Write(_ context.Context, cmd robot.Command) error {
	s.lastPayload = cmd.Payload
	return nil
}
func (s *staticConnector) Close() error { return nil }
