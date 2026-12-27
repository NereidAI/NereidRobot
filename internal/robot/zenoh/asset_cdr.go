// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/json"
	"fmt"

	"github.com/edgexfoundry/device-robot/internal/asset"
)

// decodeAssetReference reads std_msgs/String carrying one ADR-0002 JSON
// reference, validates it, and emits canonical compact JSON. It never decodes
// or caches the referenced asset bytes.
func decodeAssetReference(payload []byte) (any, error) {
	r, err := newCDRReader(payload)
	if err != nil {
		return nil, err
	}
	text, err := r.cdrStringLimited(asset.MaxReferenceBytes + 1)
	if err != nil {
		return nil, fmt.Errorf("asset reference string: %w", err)
	}
	ref, err := asset.Parse([]byte(text))
	if err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(ref)
	if err != nil {
		return nil, fmt.Errorf("canonical asset reference: %w", err)
	}
	return string(canonical), nil
}
