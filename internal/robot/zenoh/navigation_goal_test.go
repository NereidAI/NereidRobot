// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"context"
	"encoding/hex"
	"math"
	"testing"

	tinyzenoh "github.com/shabunin/tiny-zenoh-go/zenoh"

	"github.com/edgexfoundry/device-robot/internal/capability"
	"github.com/edgexfoundry/device-robot/internal/robot"
)

// navProps builds device properties with one Navigation-bound action mapping
// under the given bridge namespace.
func navProps(namespace string) map[string]any {
	props := validActionProps([]any{
		map[string]any{
			actionPropertyName:       "NavigateToPose",
			actionPropertySendGoal:   "navigate_to_pose/_action/send_goal",
			actionPropertyGetResult:  "navigate_to_pose/_action/get_result",
			actionPropertyCancelGoal: "navigate_to_pose/_action/cancel_goal",
			actionPropertyGoalCodec:  goalCodecRawCDR,
			actionPropertyNavigation: true,
			actionPropertyTimeoutMs:  1000,
		},
	})
	props[PropertyNamespace] = namespace
	return props
}

func newNavConnector(t *testing.T, namespace string, fake *fakeSession) *Connector {
	t.Helper()
	connector, err := NewConnector(navProps(namespace), robot.Options{DeviceName: "nav-probe"})
	if err != nil {
		t.Fatalf("NewConnector: %v", err)
	}
	c := connector.(*Connector)
	c.session = fake
	return c
}

func TestEncodeNavigationGoalGolden(t *testing.T) {
	t.Parallel()

	// PoseStamped: stamp 0, frame_id "map", position (1, 2, 0), identity
	// quaternion for yaw 0.
	got, err := encodeNavigationGoal(capability.NavigationGoal{XM: 1, YM: 2, ThetaRad: 0, Frame: "map"})
	if err != nil {
		t.Fatal(err)
	}
	want := "00010000" +
		"0000000000000000" + // stamp
		"040000006d617000" + // frame_id "map" + NUL, aligned to 4
		"000000000000f03f" + // x = 1.0
		"0000000000000040" + // y = 2.0
		"0000000000000000" + // z = 0
		"0000000000000000" + // qx
		"0000000000000000" + // qy
		"0000000000000000" + // qz
		"000000000000f03f" // qw = 1.0
	if hex.EncodeToString(got) != want {
		t.Fatalf("PoseStamped = %x\nwant %s", got, want)
	}

	// Yaw 3*pi/2 wraps to -pi/2: qz=-sqrt(2)/2, qw=+sqrt(2)/2.
	decoded, err := decodeNavigationGoal(mustEncode(t, capability.NavigationGoal{
		XM: 0.5, YM: -1, ThetaRad: 3 * math.Pi / 2, Frame: "odom",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Frame != "odom" || decoded.XM != 0.5 || decoded.YM != -1 ||
		math.Abs(decoded.ThetaRad+math.Pi/2) > 1e-12 {
		t.Fatalf("decoded = %+v, want yaw wrapped to -pi/2", decoded)
	}

	for name, goal := range map[string]capability.NavigationGoal{
		"bad frame": {XM: 0, YM: 0, ThetaRad: 0, Frame: "geo"},
		"nan":       {XM: math.NaN(), YM: 0, ThetaRad: 0, Frame: "map"},
		"inf":       {XM: 0, YM: 0, ThetaRad: math.Inf(1), Frame: "map"},
	} {
		if _, err := encodeNavigationGoal(goal); err == nil {
			t.Fatalf("%s must be rejected", name)
		}
	}
}

func mustEncode(t *testing.T, goal capability.NavigationGoal) []byte {
	t.Helper()
	raw, err := encodeNavigationGoal(goal)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestNavigationActionBindingAndNamespaces(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		namespace string
		wantKey   string
	}{
		{"bot1", "bot1/navigate_to_pose/_action/send_goal"},
		{"/bot2/", "bot2/navigate_to_pose/_action/send_goal"},
		{"", "navigate_to_pose/_action/send_goal"},
	} {
		c := newNavConnector(t, tc.namespace, &fakeSession{})
		if !c.IsNavigationAction("NavigateToPose") {
			t.Fatalf("namespace %q: NavigateToPose must be the navigation action", tc.namespace)
		}
		if c.IsNavigationAction("OtherAction") {
			t.Fatalf("namespace %q: unknown action must not be navigation", tc.namespace)
		}
		if got := c.cfg.actions["NavigateToPose"].sendGoal; got != tc.wantKey {
			t.Fatalf("namespace %q: sendGoal key = %q, want %q", tc.namespace, got, tc.wantKey)
		}
	}
}

func TestSendNavigationGoalAndCancelActive(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replyByKey: map[string][]tinyzenoh.Reply{
			"bot2/navigate_to_pose/_action/send_goal": {
				replySample("00010000010000000000000000000000"),
			},
			"bot2/navigate_to_pose/_action/cancel_goal": {
				replySample("0001000000"),
			},
		},
	}
	c := newNavConnector(t, "bot2", fake)

	handle, err := c.SendNavigationGoal(context.Background(), capability.NavigationGoal{
		XM: 1, YM: 2, ThetaRad: math.Pi, Frame: "map",
	})
	if err != nil {
		t.Fatal(err)
	}
	if handle.Action != "NavigateToPose" || handle.Status != robot.GoalStatusAccepted {
		t.Fatalf("handle = %+v", handle)
	}
	if call := fake.gets[0]; call.selector != "bot2/navigate_to_pose/_action/send_goal" {
		t.Fatalf("send selector = %q", call.selector)
	}

	resolved, err := c.CancelNavigationGoal(context.Background(), "")
	if err != nil || resolved != handle.ID {
		t.Fatalf("cancel active = %q, %v; want %q", resolved, err, handle.ID)
	}
	if c.goals[handle.ID].status != robot.GoalStatusCanceling {
		t.Fatalf("status = %q, want canceling", c.goals[handle.ID].status)
	}
	if _, err := c.CancelNavigationGoal(context.Background(), "0123456789abcdef0123456789abcdef"); err == nil {
		t.Fatal("unknown navigation goal must be rejected")
	}
}

func TestSendNavigationGoalWithoutBindingFailsClosed(t *testing.T) {
	t.Parallel()
	props := validActionProps([]any{
		map[string]any{
			actionPropertyName:       "demo_action",
			actionPropertySendGoal:   "demo/_action/send_goal",
			actionPropertyGetResult:  "demo/_action/get_result",
			actionPropertyCancelGoal: "demo/_action/cancel_goal",
			actionPropertyGoalCodec:  goalCodecRawCDR,
		},
	})
	connector, err := NewConnector(props, robot.Options{DeviceName: "no-nav"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connector.(*Connector).SendNavigationGoal(context.Background(), capability.NavigationGoal{
		XM: 1, YM: 2, Frame: "map",
	}); err == nil {
		t.Fatal("unbound navigation must fail closed")
	}
}
