<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# ADR-001: Transport-neutral robot connector abstraction

- Status: Accepted
- Date: 2026-12-04
- Deciders: NereidRobot maintainers
- Related: ADR-002 (EdgeX device mapping), NereidFleet bridge-first Zenoh
  decision

## Context

NereidRobot is an EdgeX Foundry device service that connects ROS 2 robots to
EdgeX. It must integrate robots from different vendors and morphologies
(wheeled AMR, quadruped, humanoid), and the first physical robot is not yet
available. A direct dependency on one ROS 2 transport mechanism would couple
the EdgeX driver to a single integration style and make the codebase
untestable before hardware arrival.

Candidate transports for a Go process talking to ROS 2:

1. **Zenoh bridge** — the robot runs `zenoh-plugin-ros2dds`; the service uses
   a pure-Go Zenoh client. This is the NereidFleet-standard bridge-first
   approach: no RMW replacement, no cgo, static binaries, cross-platform.
2. **rosbridge_suite** — a WebSocket/JSON bridge on the robot, consumed by a
   Go client. Simple, but adds a ROS package, weak typing, and limited action
   support.
3. **Native DDS via cgo** — a Go binding to CycloneDDS. No bridge process, but
   cgo breaks the static `CGO_ENABLED=0` build and complicates arm64
   cross-compilation.
4. **Native ROS node sidecar** — an rclpy/rclrs process exposing gRPC. Full
   ROS type and action support, but another long-lived service to deploy and
   operate on every robot.

## Decision

Introduce a transport-neutral boundary in `internal/robot`:

- `robot.Connector` is the per-device session interface: `Connect`, `Read`,
  `Write`, `Close`, plus streaming telemetry through an injected `Emit`
  callback.
- `robot.Factory` builds a connector from one EdgeX device's `Robot` protocol
  properties; `robot.Registry` maps the `Robot.Kind` selector to factories.
- The EdgeX driver (`internal/driver`) depends only on these abstractions.
  Transport-specific clients must never be imported by the driver package.
- The first implementation is an in-process `mock` connector
  (`internal/robot/mock`, `Kind: mock`) that emits deterministic telemetry and
  records writes. It needs no hardware or external process and is the basis
  of unit tests and CI.
- The planned primary production implementation is a Zenoh connector
  (`Kind: zenoh`) following the NereidFleet bridge-first topology. Its
  selector constant is reserved now; the factory registers when the
  implementation lands. rosbridge and sidecar connectors remain possible
  later without driver changes.

## Consequences

- New robot families or transports are added as factory-registered packages;
  the driver, device profiles, and CI stay untouched.
- Selection is per device through protocol properties, so one service can
  admit mixed transports simultaneously.
- The `internal/robot` package must stay EdgeX-free (its own logger interface
  and neutral value-type constants) to preserve the seam; the driver owns all
  EdgeX type mapping.
- The mock connector is a permanent test fixture, not throwaway code: its
  resource names and value types are part of the contract exercised by CI.
- Production telemetry cannot be validated until hardware or a simulated
  Zenoh/ROS 2 environment exists; ADR-002 keeps the EdgeX mapping testable in
  the meantime.
