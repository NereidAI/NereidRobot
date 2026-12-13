// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package mock

import (
	"context"
	"fmt"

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

// Compile-time guard that the mock satisfies the optional action contract.
var _ robot.ActionConnector = (*Connector)(nil)
