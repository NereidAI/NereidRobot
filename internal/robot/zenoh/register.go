// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import "github.com/edgexfoundry/device-robot/internal/robot"

// Register installs the Zenoh connector factory under robot.KindZenoh on
// the given registry. The driver calls this from Initialize; no transport
// client leaks outside this package (ADR-001).
func Register(registry *robot.Registry) error {
	return registry.Register(robot.KindZenoh, NewConnector)
}
