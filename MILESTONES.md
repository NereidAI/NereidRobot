<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# NereidRobot milestones

A checked item means the capability is implemented and covered by repository
tests; it does not imply hardware or production acceptance.

## M0 — Repository skeleton and CI (done)

- [x] Legal and governance files (LICENSE, NOTICE, CONTRIBUTING, SECURITY,
      Code of Conduct, DCO workflow).
- [x] Go module `github.com/edgexfoundry/device-robot`, EdgeX Device SDK
      v4.0.2 bootstrap, service key `device-robot`.
- [x] Transport-neutral connector boundary (`internal/robot`) with factory
      registry and per-device `Robot.Kind` selection.
- [x] Mock connector emitting deterministic telemetry and accepting writes,
      with hardware-free unit tests.
- [x] Full `ProtocolDriver` lifecycle, cached reads, async event emission,
      custom config hot-reload, generic telemetry profile.
- [x] Makefile, multi-stage Dockerfile (amd64+arm64, pure Go, no cgo), OCI
      archive verification, CI / publish-dev / release / dependabot
      workflows.

## M1 — Zenoh/ROS 2 connector (next)

- [ ] Pure-Go Zenoh client factory registered as `Kind: zenoh`; robot side
      runs `zenoh-plugin-ros2dds` (bridge-first, no RMW replacement).
- [ ] Topic → `robot.Reading` mapping declared in protocol properties;
      service/action calls behind `Connector.Write`.
- [ ] Reconnect/backoff, per-robot namespace handling, DDS isolation
      guidance documented (align with NereidFleet Free Fleet topology).
- [ ] Simulator-based acceptance suite (ROS 2 talker/listener or Gazebo)
      gated separately from the default unit suite.

## M2 — First hardware acceptance

- [ ] On-robot bring-up on the reference wheeled platform; validate
      telemetry latency, reconnect behavior, and e-stop command path.
- [ ] Co-located compose deployment (`deploy/robot/`, ADR-003) validated on
      a Docker-capable robot: host-network bridge sidecar, loopback Zenoh,
      device service reaching EdgeX core off-host.
- [ ] Vendor profile extension (resources beyond the generic telemetry set)
      and profile/connector change checklist.
- [ ] NereidEdge northbound integration: events reach NereidLink through the
      application service without NereidRobot holding MQTT credentials.

## M3 — Multi-vendor expansion

- [ ] Additional connector(s) only where Zenoh bridging cannot cover a robot
      family (for example rosbridge or a gRPC sidecar), each as its own
      registered package behind the same boundary.
- [ ] Heterogeneous fleet validation together with NereidFleet fleet
      adapters; document morphology-specific command capabilities.
