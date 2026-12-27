// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/json"
	"fmt"
	"strings"
)

// encodeTriggerRequest validates a neutral trigger write and builds the empty
// std_srvs/Trigger request body. The service takes no parameters; accepting
// only an empty payload or an empty JSON object prevents callers from assuming
// unsupported map names or other arguments were forwarded.
func encodeTriggerRequest(payload string) ([]byte, error) {
	if trimmed := strings.TrimSpace(payload); trimmed != "" {
		var args map[string]any
		if err := json.Unmarshal([]byte(trimmed), &args); err != nil || args == nil || len(args) != 0 {
			return nil, fmt.Errorf("trigger command accepts only an empty payload or {}")
		}
	}
	return append([]byte(nil), cdrLEHeader[:]...), nil
}

// decodeTriggerResponse reads std_srvs/Trigger_Response: one success boolean
// followed by a human-readable message. The message commonly contains the
// robot-side result JSON after a successful map save.
func decodeTriggerResponse(payload []byte) (bool, string, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return false, "", err
	}
	success, err := r.boolean()
	if err != nil {
		return false, "", fmt.Errorf("trigger success: %w", err)
	}
	message, err := r.cdrString()
	if err != nil {
		return false, "", fmt.Errorf("trigger message: %w", err)
	}
	return success, message, nil
}
