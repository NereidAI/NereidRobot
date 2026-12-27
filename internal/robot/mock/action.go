// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package mock

import (
	"context"
	"fmt"

	"github.com/edgexfoundry/device-robot/internal/capability"
	"github.com/edgexfoundry/device-robot/internal/robot"
)

// mockGoal is the in-memory lifecycle record for one accepted goal.
type mockGoal struct {
	action string
	status string
}

// SendGoal accepts the goal and records it as already finished, modeling an
// action server that completes deterministically with no hardware. The
// returned handle still reports the accepted state of the submission moment.
func (c *Connector) SendGoal(_ context.Context, req robot.GoalRequest) (robot.GoalHandle, error) {
	if req.Action == "" {
		return robot.GoalHandle{}, fmt.Errorf("mock goal request requires an action name")
	}

	c.mu.Lock()
	c.goalSeq++
	id := fmt.Sprintf("%032x", c.goalSeq)
	c.goals[id] = mockGoal{action: req.Action, status: string(robot.GoalStatusSucceeded)}
	c.mu.Unlock()

	return robot.GoalHandle{
		ID:     id,
		Action: req.Action,
		Status: robot.GoalStatusAccepted,
	}, nil
}

// GetGoalResult returns the recorded terminal state. An unknown goal ID is an
// error so callers cannot mistake a missing goal for a live one.
func (c *Connector) GetGoalResult(_ context.Context, action, goalID string) (robot.GoalResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	goal, ok := c.goals[goalID]
	if !ok || goal.action != action {
		return robot.GoalResult{}, fmt.Errorf("mock connector has no goal %q for action %q", goalID, action)
	}
	return robot.GoalResult{Status: robot.GoalStatus(goal.status)}, nil
}

// CancelGoal marks a known goal canceled. The mock has no executing work to
// interrupt, so cancellation is a terminal state transition.
func (c *Connector) CancelGoal(_ context.Context, action, goalID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	goal, ok := c.goals[goalID]
	if !ok || goal.action != action {
		return fmt.Errorf("mock connector cannot cancel unknown goal %q for action %q", goalID, action)
	}
	goal.status = string(robot.GoalStatusCanceled)
	c.goals[goalID] = goal
	return nil
}

// SendNavigationGoal records one canonical navigation goal as accepted.
// The action name is the canonical navigation.goal identifier so Fleet and
// Agent tests can exercise the navigation contract without a Nav2 server.
func (c *Connector) SendNavigationGoal(_ context.Context, goal capability.NavigationGoal) (robot.GoalHandle, error) {
	if !capability.ValidFrame(goal.Frame) {
		return robot.GoalHandle{}, fmt.Errorf("navigation goal frame must be map or odom, got %q", goal.Frame)
	}
	c.mu.Lock()
	c.goalSeq++
	id := fmt.Sprintf("%032x", c.goalSeq)
	c.goals[id] = mockGoal{action: capability.CapabilityNavigationGoal, status: string(robot.GoalStatusAccepted)}
	c.mu.Unlock()
	return robot.GoalHandle{ID: id, Action: capability.CapabilityNavigationGoal, Status: robot.GoalStatusAccepted}, nil
}

// GetNavigationGoalStatus advances the mock's deterministic lifecycle:
// accepted -> executing -> succeeded. Terminal goals stay terminal.
func (c *Connector) GetNavigationGoalStatus(_ context.Context, goalID string) (robot.GoalResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	goal, ok := c.goals[goalID]
	if !ok || goal.action != capability.CapabilityNavigationGoal {
		return robot.GoalResult{}, fmt.Errorf("mock connector has no navigation goal %q", goalID)
	}
	switch goal.status {
	case string(robot.GoalStatusAccepted):
		goal.status = string(robot.GoalStatusExecuting)
	case string(robot.GoalStatusExecuting):
		goal.status = string(robot.GoalStatusSucceeded)
	}
	c.goals[goalID] = goal
	return robot.GoalResult{Status: robot.GoalStatus(goal.status)}, nil
}

// CancelNavigationGoal marks the named (or, when empty, the most recent
// non-terminal) navigation goal canceled and returns the resolved ID.
func (c *Connector) CancelNavigationGoal(_ context.Context, goalID string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if goalID == "" {
		for id, goal := range c.goals {
			if goal.action == capability.CapabilityNavigationGoal &&
				goal.status != string(robot.GoalStatusSucceeded) &&
				goal.status != string(robot.GoalStatusCanceled) {
				goalID = id
				break
			}
		}
	}
	goal, ok := c.goals[goalID]
	if !ok || goal.action != capability.CapabilityNavigationGoal {
		return "", fmt.Errorf("mock connector cannot cancel unknown navigation goal %q", goalID)
	}
	goal.status = string(robot.GoalStatusCanceled)
	c.goals[goalID] = goal
	return goalID, nil
}

// Compile-time guard that the mock satisfies the optional action contract.
var _ robot.ActionConnector = (*Connector)(nil)
var _ robot.NavigationGoalConnector = (*Connector)(nil)
