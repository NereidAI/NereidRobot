// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	tinyzenoh "github.com/shabunin/tiny-zenoh-go/zenoh"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

const (
	sendGoalKey   = "bot1/demo/_action/send_goal"
	getResultKey  = "bot1/demo/_action/get_result"
	cancelGoalKey = "bot1/demo/_action/cancel_goal"
)

func newActionConnector(t *testing.T, fake *fakeSession) *Connector {
	t.Helper()
	props := validActionProps([]any{
		map[string]any{
			actionPropertyName:       "demo_action",
			actionPropertySendGoal:   "demo/_action/send_goal",
			actionPropertyGetResult:  "demo/_action/get_result",
			actionPropertyCancelGoal: "demo/_action/cancel_goal",
			actionPropertyGoalCodec:  goalCodecRawCDR,
			actionPropertyTimeoutMs:  1000,
		},
	})
	connector, err := NewConnector(props, robot.Options{DeviceName: "action-probe"})
	if err != nil {
		t.Fatalf("NewConnector: %v", err)
	}
	c := connector.(*Connector)
	c.session = fake
	return c
}

func replySample(hexPayload string) tinyzenoh.Reply {
	raw, err := hex.DecodeString(hexPayload)
	if err != nil {
		panic("bad test fixture hex: " + hexPayload)
	}
	return tinyzenoh.Reply{Sample: &tinyzenoh.Sample{Payload: raw}}
}

func TestSendGoalAccepted(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replyByKey: map[string][]tinyzenoh.Reply{
			sendGoalKey: {replySample("00010000010000000000000000000000")},
		},
	}
	c := newActionConnector(t, fake)

	handle, err := c.SendGoal(context.Background(), robot.GoalRequest{
		Action:  "demo_action",
		Payload: "aabbccdd",
	})
	if err != nil {
		t.Fatalf("SendGoal: %v", err)
	}
	if handle.Status != robot.GoalStatusAccepted || handle.Action != "demo_action" {
		t.Fatalf("handle = %+v", handle)
	}
	if len(handle.ID) != 32 {
		t.Fatalf("goal ID = %q, want 32 hex chars", handle.ID)
	}

	call := fake.gets[0]
	if call.selector != sendGoalKey || call.timeout != time.Second {
		t.Fatalf("call = %+v", call)
	}
	// Shared SendGoal framing prefix, then the raw goal body at the tail.
	wantPrefix := "0001000000000000000000000100000000000000"
	if got := hex.EncodeToString(call.payload[:20]); got != wantPrefix {
		t.Fatalf("framing prefix = %s, want %s", got, wantPrefix)
	}
	if tail := hex.EncodeToString(call.payload[len(call.payload)-4:]); tail != "aabbccdd" {
		t.Fatalf("goal body tail = %s, want aabbccdd", tail)
	}
	// The handle ID must be the UUID embedded in the request.
	if hex.EncodeToString(call.payload[20:36]) != handle.ID {
		t.Fatal("goal handle ID does not match the wire UUID")
	}
}

func TestSendGoalRejectedIsNotTransportError(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replyByKey: map[string][]tinyzenoh.Reply{
			sendGoalKey: {replySample("00010000000000000000000000000000")},
		},
	}
	c := newActionConnector(t, fake)

	handle, err := c.SendGoal(context.Background(), robot.GoalRequest{
		Action: "demo_action", Payload: "",
	})
	if err != nil {
		t.Fatalf("rejection is a result, not an error: %v", err)
	}
	if handle.Status != robot.GoalStatusRejected {
		t.Fatalf("status = %q, want rejected", handle.Status)
	}
}

func TestSendGoalValidation(t *testing.T) {
	t.Parallel()

	t.Run("unknown action", func(t *testing.T) {
		t.Parallel()
		c := newActionConnector(t, &fakeSession{})
		if _, err := c.SendGoal(context.Background(), robot.GoalRequest{Action: "nope"}); err == nil {
			t.Fatal("unknown action must be rejected")
		}
	})
	t.Run("malformed goal body", func(t *testing.T) {
		t.Parallel()
		c := newActionConnector(t, &fakeSession{})
		if _, err := c.SendGoal(context.Background(), robot.GoalRequest{
			Action: "demo_action", Payload: "zz",
		}); err == nil {
			t.Fatal("non-hex goal body must be rejected")
		}
	})
	t.Run("query failure propagates", func(t *testing.T) {
		t.Parallel()
		c := newActionConnector(t, &fakeSession{getErr: errors.New("bridge down")})
		if _, err := c.SendGoal(context.Background(), robot.GoalRequest{
			Action: "demo_action", Payload: "",
		}); err == nil {
			t.Fatal("transport error must propagate")
		}
	})
}

func TestGetGoalResultRoundTrip(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replyByKey: map[string][]tinyzenoh.Reply{
			sendGoalKey:  {replySample("00010000010000000000000000000000")},
			getResultKey: {replySample("0001000004000000aabbccdd")},
		},
	}
	c := newActionConnector(t, fake)

	handle, err := c.SendGoal(context.Background(), robot.GoalRequest{Action: "demo_action"})
	if err != nil {
		t.Fatalf("SendGoal: %v", err)
	}
	result, err := c.GetGoalResult(context.Background(), "demo_action", handle.ID)
	if err != nil {
		t.Fatalf("GetGoalResult: %v", err)
	}
	if result.Status != robot.GoalStatusSucceeded || result.Payload != "aabbccdd" {
		t.Fatalf("result = %+v", result)
	}

	resultCall := fake.gets[1]
	if resultCall.selector != getResultKey || len(resultCall.payload) != 20 {
		t.Fatalf("GetResult call = %+v", resultCall)
	}
	if hex.EncodeToString(resultCall.payload[4:]) != handle.ID {
		t.Fatal("GetResult request must carry the original goal UUID")
	}
}

func TestGetGoalResultUnknownGoal(t *testing.T) {
	t.Parallel()

	c := newActionConnector(t, &fakeSession{})
	if _, err := c.GetGoalResult(context.Background(), "demo_action", "0123456789abcdef0123456789abcdef"); err == nil {
		t.Fatal("unknown goal ID must be rejected without a query")
	}
}

func TestCancelGoalRoundTrip(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replyByKey: map[string][]tinyzenoh.Reply{
			sendGoalKey:   {replySample("00010000010000000000000000000000")},
			cancelGoalKey: {replySample("0001000000")},
		},
	}
	c := newActionConnector(t, fake)

	handle, err := c.SendGoal(context.Background(), robot.GoalRequest{Action: "demo_action"})
	if err != nil {
		t.Fatalf("SendGoal: %v", err)
	}
	if err := c.CancelGoal(context.Background(), "demo_action", handle.ID); err != nil {
		t.Fatalf("CancelGoal: %v", err)
	}

	cancelCall := fake.gets[1]
	if cancelCall.selector != cancelGoalKey {
		t.Fatalf("cancel selector = %q", cancelCall.selector)
	}
	if hex.EncodeToString(cancelCall.payload[len(cancelCall.payload)-16:]) != handle.ID {
		t.Fatal("CancelGoal request must carry the goal UUID")
	}
	if got := c.goals[handle.ID].status; got != robot.GoalStatusCanceling {
		t.Fatalf("goal status after cancel = %q, want canceling", got)
	}

	// A non-zero action server return code is surfaced as an error.
	fake.replyByKey[cancelGoalKey] = []tinyzenoh.Reply{replySample("0001000002")}
	if err := c.CancelGoal(context.Background(), "demo_action", handle.ID); err == nil {
		t.Fatal("CancelGoal return code 2 (unknown goal) must fail")
	}
}

func TestZenohConnectorSatisfiesActionContract(t *testing.T) {
	t.Parallel()

	var _ robot.ActionConnector = (*Connector)(nil)
}
