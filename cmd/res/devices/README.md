<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Provisioned devices

YAML files in this directory are auto-loaded by the device SDK at startup.
The service ships no robot device by default: robots are normally provisioned
through EdgeX core-metadata (by an operator or a northbound service such as
NereidEdge), because transport endpoints and credentials are
deployment-specific.

For local development without hardware, drop a file such as
`example-robot.mock.yaml` here. The mock connector emits deterministic
telemetry on a ticker and needs no external process:

```yaml
# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

deviceList:
  - name: example-robot-mock
    profileName: nereid-robot-telemetry
    description: Example mock robot for local development only
    labels:
      - nereid
      - robot
      - mock
    protocols:
      Robot:
        # Kind selects the connector factory. Absent Kind defaults to mock.
        Kind: mock
        # Telemetry tick interval in milliseconds.
        PeriodMs: "1000"
```

The Zenoh/ROS 2 transport (`Kind: zenoh`, robot-side
`zenoh-plugin-ros2dds`, pure-Go client per ADR-004) is implemented. Its
provisioning template is `wheeltec-bot1.zenoh.yaml.example`: `Endpoint`
is the bridge Zenoh listener reachable from the service container,
`Namespace` matches the bridge namespace, `Subscriptions` bind bridge
keys to profile resources with a CDR message codec, and `Writes` map
writable resources back onto ROS 2 topics.
