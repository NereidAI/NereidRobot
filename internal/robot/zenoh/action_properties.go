// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// PropertyActions lists the ROS 2 action mappings one device can invoke.
const PropertyActions = "Actions"

// Action mapping property keys. Action names and ROS wire names live only in
// the device template; the neutral contract never references them.
const (
	actionPropertyName       = "Action"
	actionPropertySendGoal   = "SendGoal"
	actionPropertyGetResult  = "GetResult"
	actionPropertyCancelGoal = "CancelGoal"
	actionPropertyFeedback   = "Feedback"
	actionPropertyGoalCodec  = "GoalCodec"
	actionPropertyTimeoutMs  = "TimeoutMs"
	// actionPropertyNavigation binds the mapping to the canonical
	// navigation.goal capability. Exactly one mapping per device may set it.
	actionPropertyNavigation = "Navigation"
)

// goalCodecRawCDR treats GoalRequest.Payload as a hex string holding the
// action-specific goal body already serialized as CDR. The connector adds the
// shared SendGoal framing (header, goal UUID) but stays unaware of the goal
// message schema, which is what keeps the contract action-agnostic.
const goalCodecRawCDR = "raw-cdr"

// actionMapping is one validated action invocation mapping.
type actionMapping struct {
	// name is the template-owned action selector used in GoalRequest.Action.
	name       string
	sendGoal   string
	getResult  string
	cancelGoal string
	// feedback is the optional full key expression for the action feedback
	// topic; empty means feedback is not subscribed.
	feedback   string
	goalCodec  string
	timeout    time.Duration
	navigation bool
}

// goalCodecNames lists the accepted GoalCodec values.
func goalCodecNames() []string {
	return []string{goalCodecRawCDR}
}

func knownGoalCodec(name string) bool {
	for _, candidate := range goalCodecNames() {
		if candidate == name {
			return true
		}
	}
	return false
}

// KnownGoalCodec reports whether name is a registered action goal codec.
func KnownGoalCodec(name string) bool {
	return knownGoalCodec(name)
}

// parseAction validates one Actions entry and resolves every key against the
// bridge namespace.
func parseAction(entry map[string]any, namespace string) (actionMapping, error) {
	name, _ := entry[actionPropertyName].(string)
	sendGoal, _ := entry[actionPropertySendGoal].(string)
	getResult, _ := entry[actionPropertyGetResult].(string)
	cancelGoal, _ := entry[actionPropertyCancelGoal].(string)
	feedback, _ := entry[actionPropertyFeedback].(string)
	goalCodec, _ := entry[actionPropertyGoalCodec].(string)
	name = strings.TrimSpace(name)
	sendGoal = strings.TrimSpace(sendGoal)
	getResult = strings.TrimSpace(getResult)
	cancelGoal = strings.TrimSpace(cancelGoal)
	feedback = strings.TrimSpace(feedback)
	goalCodec = strings.TrimSpace(goalCodec)

	if name == "" || sendGoal == "" || getResult == "" || cancelGoal == "" || goalCodec == "" {
		return actionMapping{}, fmt.Errorf("%s, %s, %s, %s and %s are all required",
			actionPropertyName, actionPropertySendGoal, actionPropertyGetResult,
			actionPropertyCancelGoal, actionPropertyGoalCodec)
	}
	if !knownGoalCodec(goalCodec) {
		return actionMapping{}, fmt.Errorf("unknown goal codec %q (supported: %s)",
			goalCodec, strings.Join(goalCodecNames(), ", "))
	}
	timeoutMs, err := nonNegativeInt(entry[actionPropertyTimeoutMs], actionPropertyTimeoutMs)
	if err != nil {
		return actionMapping{}, err
	}
	timeout := defaultQueryTimeout
	if timeoutMs > 0 {
		timeout = time.Duration(timeoutMs) * time.Millisecond
	}
	navigation, err := parseBoolProperty(entry[actionPropertyNavigation], actionPropertyNavigation)
	if err != nil {
		return actionMapping{}, err
	}
	mapping := actionMapping{
		name:       name,
		sendGoal:   joinKey(namespace, sendGoal),
		getResult:  joinKey(namespace, getResult),
		cancelGoal: joinKey(namespace, cancelGoal),
		goalCodec:  goalCodec,
		timeout:    timeout,
		navigation: navigation,
	}
	if feedback != "" {
		mapping.feedback = joinKey(namespace, feedback)
	}
	return mapping, nil
}

// parseBoolProperty accepts an absent value (false), a YAML/JSON bool, or a
// case-insensitive boolean string, matching EdgeX property decoding.
func parseBoolProperty(raw any, name string) (bool, error) {
	if raw == nil {
		return false, nil
	}
	switch v := raw.(type) {
	case bool:
		return v, nil
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return false, fmt.Errorf("%s must be a boolean, got %q", name, v)
		}
		return parsed, nil
	default:
		return false, fmt.Errorf("%s must be a boolean, got %T", name, raw)
	}
}

// buildGoalBody turns a GoalRequest payload into the action-specific goal body
// bytes using the mapping's goal codec. The returned bytes are embedded after
// the shared SendGoal framing.
func buildGoalBody(codec, payload string) ([]byte, error) {
	switch codec {
	case goalCodecRawCDR:
		body, err := hex.DecodeString(strings.TrimSpace(payload))
		if err != nil {
			return nil, fmt.Errorf("raw-cdr goal body must be hex: %w", err)
		}
		return body, nil
	default:
		return nil, fmt.Errorf("unsupported goal codec %q", codec)
	}
}
