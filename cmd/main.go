// Copyright (C) 2017-2018 Canonical Ltd
// Copyright (C) 2018-2019 IOTech Ltd
// Copyright (C) 2026 NereidAI
//
// SPDX-License-Identifier: Apache-2.0
//
// Based on EdgeX device-sdk-go example/cmd/device-simple/main.go and modified
// for NereidRobot.

// Command device-robot is the EdgeX device service entry point. It wires the
// transport-neutral robot protocol driver into the EdgeX device SDK
// bootstrap.
package main

import (
	"github.com/edgexfoundry/device-sdk-go/v4/pkg/startup"

	device_robot "github.com/edgexfoundry/device-robot"
	"github.com/edgexfoundry/device-robot/internal/driver"
)

// serviceName is the EdgeX service key; it must match the configuration
// Service.Name used by core-metadata and the compose deployment.
const serviceName string = "device-robot"

func main() {
	d := driver.NewRobotDriver()
	startup.Bootstrap(serviceName, device_robot.Version, d)
}
