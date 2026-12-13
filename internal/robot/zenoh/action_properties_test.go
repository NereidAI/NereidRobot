// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"testing"
	"time"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

func validActionProps(actions []any) map[string]any {
	return map[string]any{
		robot.PropertyKind:    robot.KindZenoh,
		PropertyEndpoint:      "tcp/zenoh-bridge:7447",
		PropertyNamespace:     "bot1",
		PropertySubscriptions: []any{},
		PropertyActions:       actions,
	}
}

func TestParseActions(t *testing.T) {
	t.Parallel()

	props := validActionProps([]any{
		map[string]any{
			actionPropertyName:       "demo_action",
			actionPropertySendGoal:   "demo/_action/send_goal",
			actionPropertyGetResult:  "demo/_action/get_result",
			actionPropertyCancelGoal: "demo/_action/cancel_goal",
			actionPropertyFeedback:   "demo/_action/feedback",
			actionPropertyGoalCodec:  goalCodecRawCDR,
			actionPropertyTimeoutMs:  2500,
		},
	})
	cfg, err := parseConfig(props)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}
	mapping, ok := cfg.actions["demo_action"]
	if !ok {
		t.Fatalf("action not registered: %v", cfg.actions)
	}
	if mapping.sendGoal != "bot1/demo/_action/send_goal" {
		t.Fatalf("sendGoal key = %q", mapping.sendGoal)
	}
	if mapping.getResult != "bot1/demo/_action/get_result" ||
		mapping.cancelGoal != "bot1/demo/_action/cancel_goal" {
		t.Fatalf("result/cancel keys = %q, %q", mapping.getResult, mapping.cancelGoal)
	}
	if mapping.feedback != "bot1/demo/_action/feedback" {
		t.Fatalf("feedback key = %q", mapping.feedback)
	}
	if mapping.timeout != 2500*time.Millisecond {
		t.Fatalf("timeout = %v", mapping.timeout)
	}

	// Feedback and timeout are optional; defaults apply.
	minimal := validActionProps([]any{
		map[string]any{
			actionPropertyName:       "minimal",
			actionPropertySendGoal:   "m/_action/send_goal",
			actionPropertyGetResult:  "m/_action/get_result",
			actionPropertyCancelGoal: "m/_action/cancel_goal",
			actionPropertyGoalCodec:  goalCodecRawCDR,
		},
	})
	cfg, err = parseConfig(minimal)
	if err != nil {
		t.Fatalf("minimal config: %v", err)
	}
	got := cfg.actions["minimal"]
	if got.feedback != "" {
		t.Fatalf("feedback must default to empty, got %q", got.feedback)
	}
	if got.timeout != defaultQueryTimeout {
		t.Fatalf("timeout = %v, want %v", got.timeout, defaultQueryTimeout)
	}
}

func TestParseActionsRejects(t *testing.T) {
	t.Parallel()

	base := map[string]any{
		actionPropertyName:       "demo_action",
		actionPropertySendGoal:   "demo/_action/send_goal",
		actionPropertyGetResult:  "demo/_action/get_result",
		actionPropertyCancelGoal: "demo/_action/cancel_goal",
		actionPropertyGoalCodec:  goalCodecRawCDR,
	}

	cases := map[string]map[string]any{
		"missing action name": without(base, actionPropertyName),
		"missing send goal":   without(base, actionPropertySendGoal),
		"missing get result":  without(base, actionPropertyGetResult),
		"missing cancel goal": without(base, actionPropertyCancelGoal),
		"unknown goal codec":  withKey(base, actionPropertyGoalCodec, "avro"),
		"negative timeout":    withKey(base, actionPropertyTimeoutMs, -1),
	}
	for name, entry := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			props := validActionProps([]any{entry})
			if _, err := parseConfig(props); err == nil {
				t.Fatalf("%s must be rejected", name)
			}
		})
	}

	t.Run("duplicate action name", func(t *testing.T) {
		t.Parallel()

		props := validActionProps([]any{
			map[string]any(base),
			map[string]any(base),
		})
		if _, err := parseConfig(props); err == nil {
			t.Fatal("duplicate action names must be rejected")
		}
	})

	t.Run("entry not a mapping", func(t *testing.T) {
		t.Parallel()

		props := validActionProps([]any{"not-a-mapping"})
		if _, err := parseConfig(props); err == nil {
			t.Fatal("non-mapping action entry must be rejected")
		}
	})
}

func TestBuildGoalBodyRawCDR(t *testing.T) {
	t.Parallel()

	body, err := buildGoalBody(goalCodecRawCDR, "aabbccdd")
	if err != nil {
		t.Fatalf("buildGoalBody: %v", err)
	}
	if len(body) != 4 || body[0] != 0xaa || body[3] != 0xdd {
		t.Fatalf("decoded body = %x", body)
	}
	if _, err := buildGoalBody(goalCodecRawCDR, "not-hex"); err == nil {
		t.Fatal("invalid hex goal body must be rejected")
	}
	if _, err := buildGoalBody("avro", "00"); err == nil {
		t.Fatal("unknown goal codec must be rejected")
	}
}

func without(src map[string]any, key string) map[string]any {
	out := make(map[string]any, len(src))
	for k, v := range src {
		if k != key {
			out[k] = v
		}
	}
	return out
}

func withKey(src map[string]any, key string, value any) map[string]any {
	out := make(map[string]any, len(src)+1)
	for k, v := range src {
		out[k] = v
	}
	out[key] = value
	return out
}
