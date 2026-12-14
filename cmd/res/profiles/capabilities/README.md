<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Capability fragments and profile composition

EdgeX binds one device to exactly one device profile, while a robot fleet
needs reusable capability sets (base connectivity, navigation, later camera,
legged, and arm capabilities). This directory resolves both requirements.

## Layout

- `robot-base.yaml`, `robot-nav.yaml`, `robot-sensor.yaml`, ...:
  capability fragments. Each fragment owns a disjoint set of generic
  resources and is never loaded directly by the EdgeX SDK (the SDK reads
  only top-level `*.yaml` files in `cmd/res/profiles`, non-recursively).
- `compositions.yaml`: declares the concrete profiles, each as an ordered
  list of fragments plus its output file name. A device selects a capability
  set by referencing the matching composed profile in `profileName`.
- The generated `../device.robot.*.yaml` files are what the SDK and
  core-metadata actually load. They are checked in so deployments need no
  build-time code generation.

## Changing resources

1. Edit or add a fragment here.
2. Run `make profiles` (`go run ./cmd/profilegen`).
3. Commit the fragments, the manifest when it changed, and the regenerated
   outputs together.

The offline golden test in `internal/provisioning` regenerates every
composition in memory and fails when a checked-in profile is out of sync, so
a forgotten regeneration breaks `make test`.

## Rules

- Resource names stay generic and free of vendor, kinematic, frame, and
  middleware vocabulary; ROS topic and type names live only in device
  mapping templates under `cmd/res/devices/`.
- A resource must be owned by exactly one fragment. Overlapping ownership
  fails composition instead of silently overriding a definition.
- Fragments only declare resources backed by an implemented codec or
  connector mechanism; capability sets with no implementation yet (for
  example camera) are not created empty.
- Device template conformance (resource existence, read/write direction,
  codec names) is checked offline in `internal/provisioning`.
