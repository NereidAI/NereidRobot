<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# L0: configuration-only onboarding

`robotx.zenoh.yaml` provisions a fictional ROS 2 robot without touching Go
code. It binds Zenoh bridge keys to neutral profile resources using codecs
that already ship in the service.

## What the example shows

- four subscriptions covering odometry, an int32 battery, a bool charging
  flag, and a uint8 vendor alarm widened to StatusWord;
- one twist write mapping;
- a commented action block with the CycloneDDS RMW deployment rule.

## Verify offline

```
go test ./examples/l0-config/...
```

The test loads the generated profiles under `cmd/res/profiles` and the real
zenoh codec registry, then runs the same conformance checker used by the
WP-06 provisioning tests. A bad resource name, wrong read/write direction, or
unknown codec fails the test before the document ever reaches a robot.

## Activate for real

Copy the document into `cmd/res/devices/` (renamed to `*.yaml`) for local
SDK auto-loading, or POST it to core-metadata. No image rebuild is needed.
