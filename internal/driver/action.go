// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package driver

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// Generic action resource names declared by the robot-nav capability
// fragment. They never name a concrete action type: the action selector
// travels inside the JSON envelope and is resolved by the connector's
// mapping template.
const (
	resourceGoal       = "Goal"
	resourceGoalQuery  = "GoalQuery"
	resourceGoalCancel = "GoalCancel"
	resourceGoalStatus = "GoalStatus"
)

// goalEnvelope is the write payload for Goal. Payload is the action-specific
// goal body as hex CDR; the connector adds the shared framing.
type goalEnvelope struct {
	Action  string `json:"action"`
	Payload string `json:"payload"`
}

// goalRef is the write payload for GoalQuery and GoalCancel.
type goalRef struct {
	Action string `json:"action"`
	ID     string `json:"id"`
}

// goalStatusValue is the JSON document emitted on GoalStatus. Result carries
// the action-specific result body as hex CDR once a query reaches a terminal
// state.
type goalStatusValue struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Status string `json:"status"`
	Result string `json:"result,omitempty"`
}

// isActionResource reports whether a profile resource is handled by the
// generic action path instead of the connector's topic Write.
func isActionResource(name string) bool {
	switch name {
	case resourceGoal, resourceGoalQuery, resourceGoalCancel:
		return true
	default:
		return false
	}
}

// handleActionWrite routes one generic action resource write to the
// connector's optional ActionConnector contract and emits the resulting
// GoalStatus reading through the same async path as connector telemetry.
func (d *RobotDriver) handleActionWrite(ctx context.Context, rt *deviceRuntime, device, resource, payload string) error {
	actions, ok := rt.connector.(robot.ActionConnector)
	if !ok {
		return fmt.Errorf("device %s connector kind %q does not support action invocation",
			device, rt.connector.Kind())
	}

	switch resource {
	case resourceGoal:
		var envelope goalEnvelope
		if err := json.Unmarshal([]byte(payload), &envelope); err != nil {
			return fmt.Errorf("device %s Goal payload must be JSON: %w", device, err)
		}
		if envelope.Action == "" {
			return fmt.Errorf("device %s Goal payload requires an action name", device)
		}
		handle, err := actions.SendGoal(ctx, robot.GoalRequest{Action: envelope.Action, Payload: envelope.Payload})
		if err != nil {
			return fmt.Errorf("device %s send goal: %w", device, err)
		}
		d.emitGoalStatus(device, goalStatusValue{
			ID: handle.ID, Action: handle.Action, Status: string(handle.Status),
		})
	case resourceGoalQuery:
		ref, err := parseGoalRef(device, resource, payload)
		if err != nil {
			return err
		}
		result, err := actions.GetGoalResult(ctx, ref.Action, ref.ID)
		if err != nil {
			return fmt.Errorf("device %s goal query: %w", device, err)
		}
		d.emitGoalStatus(device, goalStatusValue{
			ID: ref.ID, Action: ref.Action, Status: string(result.Status), Result: result.Payload,
		})
	case resourceGoalCancel:
		ref, err := parseGoalRef(device, resource, payload)
		if err != nil {
			return err
		}
		if err := actions.CancelGoal(ctx, ref.Action, ref.ID); err != nil {
			return fmt.Errorf("device %s cancel goal: %w", device, err)
		}
		// A zero return code means the cancel request was accepted; the
		// terminal canceled state is confirmed later through GoalQuery.
		d.emitGoalStatus(device, goalStatusValue{
			ID: ref.ID, Action: ref.Action, Status: string(robot.GoalStatusCanceling),
		})
	default:
		return fmt.Errorf("device %s unknown action resource %q", device, resource)
	}
	return nil
}

func parseGoalRef(device, resource, payload string) (goalRef, error) {
	var ref goalRef
	if err := json.Unmarshal([]byte(payload), &ref); err != nil {
		return goalRef{}, fmt.Errorf("device %s %s payload must be JSON: %w", device, resource, err)
	}
	if ref.Action == "" || ref.ID == "" {
		return goalRef{}, fmt.Errorf("device %s %s payload requires action and id", device, resource)
	}
	return ref, nil
}

// emitGoalStatus caches and forwards one GoalStatus reading as a String value,
// so synchronous GETs and the SDK async channel see the same state.
func (d *RobotDriver) emitGoalStatus(device string, status goalStatusValue) {
	body, err := json.Marshal(status)
	if err != nil {
		d.lc.Errorf("Failed to encode GoalStatus for %s: %v", device, err)
		return
	}
	d.emit(device, []robot.Reading{{
		Resource:  resourceGoalStatus,
		ValueType: robot.ValueTypeString,
		Value:     string(body),
		Origin:    time.Now().UnixNano(),
	}})
}
