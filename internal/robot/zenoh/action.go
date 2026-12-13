// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"context"
	"encoding/hex"
	"fmt"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// goalState is the connector-lifecycle record for one submitted goal. It
// outlives the EdgeX request that started the goal, so later result and
// cancel calls can validate the goal ID without trusting the caller.
type goalState struct {
	action string
	uuid   [16]byte
	status robot.GoalStatus
}

// SendGoal submits one action goal through the bridge send_goal queryable and
// records the handle. A server-side rejection is returned as a handle with
// GoalStatusRejected, not as a transport error; only protocol and encoding
// failures are errors.
func (c *Connector) SendGoal(ctx context.Context, req robot.GoalRequest) (robot.GoalHandle, error) {
	mapping, ok := c.cfg.actions[req.Action]
	if !ok {
		return robot.GoalHandle{}, fmt.Errorf("zenoh action %q is not mapped", req.Action)
	}
	goalBody, err := buildGoalBody(mapping.goalCodec, req.Payload)
	if err != nil {
		return robot.GoalHandle{}, fmt.Errorf("action %s goal body: %w", req.Action, err)
	}
	uuid, err := newGoalUUID()
	if err != nil {
		return robot.GoalHandle{}, err
	}

	reply, err := c.query(ctx, mapping.sendGoal, encodeSendGoalRequest(uuid, goalBody), mapping.timeout)
	if err != nil {
		return robot.GoalHandle{}, fmt.Errorf("action %s send_goal: %w", req.Action, err)
	}
	accepted, err := decodeSendGoalResponse(reply)
	if err != nil {
		return robot.GoalHandle{}, fmt.Errorf("action %s send_goal response: %w", req.Action, err)
	}

	status := robot.GoalStatusAccepted
	if !accepted {
		status = robot.GoalStatusRejected
	}
	id := goalUUIDToHex(uuid)
	c.mu.Lock()
	c.goals[id] = &goalState{action: req.Action, uuid: uuid, status: status}
	c.mu.Unlock()

	return robot.GoalHandle{ID: id, Action: req.Action, Status: status}, nil
}

// GetGoalResult queries the action server for the current result of a goal
// previously submitted through this connector and refreshes the lifecycle
// record. The action-specific result body is surfaced as CDR hex.
func (c *Connector) GetGoalResult(ctx context.Context, action, goalID string) (robot.GoalResult, error) {
	state, mapping, err := c.lookupGoal(action, goalID)
	if err != nil {
		return robot.GoalResult{}, err
	}

	reply, err := c.query(ctx, mapping.getResult, encodeGetResultRequest(state.uuid), mapping.timeout)
	if err != nil {
		return robot.GoalResult{}, fmt.Errorf("action %s get_result: %w", action, err)
	}
	decoded, err := decodeGetResultResponse(reply)
	if err != nil {
		return robot.GoalResult{}, fmt.Errorf("action %s get_result response: %w", action, err)
	}

	c.mu.Lock()
	if recorded, ok := c.goals[goalID]; ok {
		recorded.status = decoded.status
	}
	c.mu.Unlock()

	return robot.GoalResult{
		Status:  decoded.status,
		Payload: hex.EncodeToString(decoded.body),
	}, nil
}

// CancelGoal requests cancellation of one known goal. A zero action server
// return code means the request was accepted; the goal only becomes
// GoalStatusCanceled once a later GetGoalResult confirms the terminal state.
func (c *Connector) CancelGoal(ctx context.Context, action, goalID string) error {
	state, mapping, err := c.lookupGoal(action, goalID)
	if err != nil {
		return err
	}

	reply, err := c.query(ctx, mapping.cancelGoal, encodeCancelGoalRequest(state.uuid), mapping.timeout)
	if err != nil {
		return fmt.Errorf("action %s cancel_goal: %w", action, err)
	}
	code, err := decodeCancelGoalResponse(reply)
	if err != nil {
		return fmt.Errorf("action %s cancel_goal response: %w", action, err)
	}
	if code != 0 {
		return fmt.Errorf("action %s cancel_goal rejected with return code %d", action, code)
	}

	c.mu.Lock()
	if recorded, ok := c.goals[goalID]; ok {
		recorded.status = robot.GoalStatusCanceling
	}
	c.mu.Unlock()
	return nil
}

// lookupGoal validates that goalID belongs to this connector and matches the
// named action, returning its recorded state and mapping. It never touches the
// network, so the connector lock is released before any query runs.
func (c *Connector) lookupGoal(action, goalID string) (goalState, actionMapping, error) {
	c.mu.Lock()
	state, ok := c.goals[goalID]
	c.mu.Unlock()
	if !ok || state.action != action {
		return goalState{}, actionMapping{},
			fmt.Errorf("zenoh connector has no goal %q for action %q", goalID, action)
	}
	return *state, c.cfg.actions[action], nil
}

// Compile-time guard that the Zenoh connector satisfies the optional action
// contract alongside the base Connector contract.
var _ robot.ActionConnector = (*Connector)(nil)
