// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package mock

import (
	"context"
	"testing"

	"github.com/edgexfoundry/device-robot/internal/capability"
	"github.com/edgexfoundry/device-robot/internal/robot"
)

func newActionMock(t *testing.T) *Connector {
	t.Helper()
	c, err := NewConnector(map[string]any{}, robot.Options{DeviceName: "mock-action"})
	if err != nil {
		t.Fatalf("NewConnector: %v", err)
	}
	return c.(*Connector)
}

func TestMockSendGoalAndResult(t *testing.T) {
	t.Parallel()

	c := newActionMock(t)
	var _ robot.ActionConnector = c

	handle, err := c.SendGoal(context.Background(), robot.GoalRequest{
		Action:  "demo_action",
		Payload: "deadbeef",
	})
	if err != nil {
		t.Fatalf("SendGoal: %v", err)
	}
	if handle.ID == "" || handle.Action != "demo_action" {
		t.Fatalf("handle = %+v, want a non-empty ID and echoed action", handle)
	}
	if handle.Status != robot.GoalStatusAccepted {
		t.Fatalf("initial status = %q, want %q", handle.Status, robot.GoalStatusAccepted)
	}

	result, err := c.GetGoalResult(context.Background(), "demo_action", handle.ID)
	if err != nil {
		t.Fatalf("GetGoalResult: %v", err)
	}
	if result.Status != robot.GoalStatusSucceeded {
		t.Fatalf("result status = %q, want %q", result.Status, robot.GoalStatusSucceeded)
	}
}

func TestMockSendGoalRejectsEmptyAction(t *testing.T) {
	t.Parallel()

	c := newActionMock(t)
	if _, err := c.SendGoal(context.Background(), robot.GoalRequest{Payload: "00"}); err == nil {
		t.Fatal("SendGoal without an action name must be rejected")
	}
}

func TestMockGoalResultUnknownID(t *testing.T) {
	t.Parallel()

	c := newActionMock(t)
	if _, err := c.GetGoalResult(context.Background(), "demo_action", "nope"); err == nil {
		t.Fatal("unknown goal ID must be rejected")
	}
}

func TestMockCancelGoal(t *testing.T) {
	t.Parallel()

	c := newActionMock(t)
	handle, err := c.SendGoal(context.Background(), robot.GoalRequest{Action: "demo_action"})
	if err != nil {
		t.Fatalf("SendGoal: %v", err)
	}
	if err := c.CancelGoal(context.Background(), "demo_action", handle.ID); err != nil {
		t.Fatalf("CancelGoal: %v", err)
	}
	result, err := c.GetGoalResult(context.Background(), "demo_action", handle.ID)
	if err != nil {
		t.Fatalf("GetGoalResult after cancel: %v", err)
	}
	if result.Status != robot.GoalStatusCanceled {
		t.Fatalf("status = %q, want %q", result.Status, robot.GoalStatusCanceled)
	}

	if err := c.CancelGoal(context.Background(), "demo_action", "unknown-id"); err == nil {
		t.Fatal("cancelling an unknown goal must fail")
	}
}

func TestMockNavigationGoalLifecycle(t *testing.T) {
	t.Parallel()

	c := newActionMock(t)
	var _ robot.NavigationGoalConnector = c
	handle, err := c.SendNavigationGoal(context.Background(), capability.NavigationGoal{
		XM: 1, YM: 2, ThetaRad: 0, Frame: "map",
	})
	if err != nil {
		t.Fatal(err)
	}
	if handle.Status != robot.GoalStatusAccepted || handle.Action != capability.CapabilityNavigationGoal {
		t.Fatalf("handle = %+v", handle)
	}
	for _, want := range []robot.GoalStatus{robot.GoalStatusExecuting, robot.GoalStatusSucceeded} {
		result, err := c.GetNavigationGoalStatus(context.Background(), handle.ID)
		if err != nil || result.Status != want {
			t.Fatalf("status = %v, %v; want %q", result.Status, err, want)
		}
	}
	if _, err := c.SendNavigationGoal(context.Background(), capability.NavigationGoal{
		XM: 0, YM: 0, Frame: "geo",
	}); err == nil {
		t.Fatal("invalid frame must be rejected")
	}

	second, err := c.SendNavigationGoal(context.Background(), capability.NavigationGoal{
		XM: 3, YM: 4, Frame: "odom",
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := c.CancelNavigationGoal(context.Background(), "")
	if err != nil || resolved != second.ID {
		t.Fatalf("cancel active = %q, %v; want %q", resolved, err, second.ID)
	}
	result, err := c.GetNavigationGoalStatus(context.Background(), second.ID)
	if err != nil || result.Status != robot.GoalStatusCanceled {
		t.Fatalf("canceled status = %v, %v", result.Status, err)
	}
}

func TestMockGoalIDsAreUnique(t *testing.T) {
	t.Parallel()

	c := newActionMock(t)
	first, _ := c.SendGoal(context.Background(), robot.GoalRequest{Action: "a"})
	second, _ := c.SendGoal(context.Background(), robot.GoalRequest{Action: "a"})
	if first.ID == second.ID {
		t.Fatalf("goal IDs must be unique, both were %q", first.ID)
	}
}
