// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package robot

import "context"

// GoalStatus is the transport-neutral lifecycle state of one action goal.
// Values mirror the ROS 2 action_msgs/GoalStatus state machine without
// carrying any vendor or action-type vocabulary; the mapping from wire
// status codes lives in the concrete connector.
type GoalStatus string

const (
	// GoalStatusUnknown is the fallback when the wire state cannot be mapped.
	GoalStatusUnknown GoalStatus = "unknown"
	// GoalStatusRejected means the action server refused the goal.
	GoalStatusRejected GoalStatus = "rejected"
	// GoalStatusAccepted means the goal was accepted and is waiting to run.
	GoalStatusAccepted GoalStatus = "accepted"
	// GoalStatusExecuting means the action server is actively running the goal.
	GoalStatusExecuting GoalStatus = "executing"
	// GoalStatusCanceling means cancellation was requested but not yet final.
	GoalStatusCanceling GoalStatus = "canceling"
	// GoalStatusSucceeded is the terminal success state.
	GoalStatusSucceeded GoalStatus = "succeeded"
	// GoalStatusCanceled is the terminal state after a successful cancel.
	GoalStatusCanceled GoalStatus = "canceled"
	// GoalStatusAborted is the terminal failure state decided by the server.
	GoalStatusAborted GoalStatus = "aborted"
)

// GoalRequest starts one action invocation. Action names the mapping owned
// by the device template; the connector never hard-codes action names.
// Payload carries the goal body in the encoding documented by the mapping's
// goal codec (CDR hex for the raw passthrough codec).
type GoalRequest struct {
	Action  string
	Payload string
}

// GoalHandle identifies one goal across independent EdgeX requests. Goal
// state lives in the connector, so the handle stays valid for later result
// retrieval and cancellation calls.
type GoalHandle struct {
	// ID is the wire goal identifier rendered as lowercase hex; on ROS 2
	// transports it is the 16-byte unique_identifier_msgs/UUID.
	ID string
	// Action echoes the mapping name from the originating GoalRequest.
	Action string
	// Status is the initial lifecycle state reported by the action server.
	Status GoalStatus
}

// GoalResult is the terminal outcome of one goal. Payload holds the
// action-specific result body using the same encoding convention as
// GoalRequest.Payload; callers that do not understand it can ignore it.
type GoalResult struct {
	Status  GoalStatus
	Payload string
}

// ActionConnector is the action-oriented extension of the Connector
// contract. Transports without an action mechanism do not implement it; the
// driver checks the interface at the call boundary instead of forcing every
// connector to carry unsupported methods.
type ActionConnector interface {
	// SendGoal submits one goal and returns the server's initial handle.
	SendGoal(ctx context.Context, req GoalRequest) (GoalHandle, error)
	// GetGoalResult fetches the current result of a previously sent goal.
	GetGoalResult(ctx context.Context, action, goalID string) (GoalResult, error)
	// CancelGoal requests cancellation of one previously sent goal.
	CancelGoal(ctx context.Context, action, goalID string) error
}
