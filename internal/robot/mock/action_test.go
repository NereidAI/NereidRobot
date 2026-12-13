// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package mock

import (
	"context"
	"testing"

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

func TestMockGoalIDsAreUnique(t *testing.T) {
	t.Parallel()

	c := newActionMock(t)
	first, _ := c.SendGoal(context.Background(), robot.GoalRequest{Action: "a"})
	second, _ := c.SendGoal(context.Background(), robot.GoalRequest{Action: "a"})
	if first.ID == second.ID {
		t.Fatalf("goal IDs must be unique, both were %q", first.ID)
	}
}
