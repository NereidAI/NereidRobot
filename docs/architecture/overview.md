<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# NereidRobot architecture overview

## Position in the NereidAI suite

NereidRobot is an EdgeX Foundry **device service** (southbound). It connects
ROS 2 robots to EdgeX; NereidEdge is the companion **application service**
(northbound) that bridges EdgeX events to NereidLink over MQTT. NereidRobot
itself never talks to NereidLink.

This service connects generic robot systems to EdgeX; it does not implement
robot behavior. The binding scope boundary, in/out-of-scope lists, and
terminology rules live in [`scope.md`](scope.md), and every new feature is
evaluated against that document first.

```text
ROS 2 robot(s)
   │  DDS topics/services/actions
   ▼
robot-side bridge (zenoh-plugin-ros2dds)
   │  transport-specific wire protocol
   ▼
NereidRobot (EdgeX device service, this repository)
   │  robot.Connector abstraction (internal/robot)
   │  EdgeX ProtocolDriver (internal/driver)
   ▼
EdgeX message bus / core-metadata / core-command
   │
   ▼
NereidEdge (application service) → NereidLink
```

## Deployment topology

In production the bridge and NereidRobot are co-located containers on the
robot host itself, alongside the EdgeX compose stack. The two containers use
different network modes because DDS discovery and EdgeX service discovery
live in different namespaces:

```text
robot host (arm64)
│ host network namespace
│  native ROS 2 nodes (DDS, host domain)
│  container zenoh-bridge (network_mode: host)
│    listens 127.0.0.1:7447 and <edgex-gateway>:7447 (rendered at deploy time)
│
│ edgex_edgex-network (owned by the EdgeX stack)
│  container device-robot → edgex-core-keeper, edgex-mqtt-broker (DNS)
│  connector endpoint: tcp/zenoh-bridge:7447
│    (entrypoint maps the name to its default-route gateway, no IP configured)
```

DDS never leaves the host, and Zenoh binds only host-internal addresses
(loopback and the EdgeX network gateway), so nothing Zenoh-related is
reachable from the robot's LAN. No subnet-specific address is tracked:
`render-bridge-config.sh` discovers the EdgeX gateway for the bridge bind,
and the image entrypoint discovers it again inside the device-service
container. The deployment artifact lives in
[`deploy/robot/`](../../deploy/robot/README.md).

The separate-host layout in the development guide
(`docs/development/local-ros2.md`) is the workstation attach workflow for
hardware-in-the-loop testing, including Docker-less robots installed with
the no-root bridge installer. Both layouts use the same bridge release and
the same connector code; only the endpoint address and network mode differ.

## Layered structure

| Layer | Package | Responsibility |
|---|---|---|
| Entry point | `cmd/main.go` | SDK bootstrap with the `device-robot` service key |
| EdgeX driver | `internal/driver` | `ProtocolDriver` lifecycle, command handling, async events, type mapping |
| Connector boundary | `internal/robot` | Transport-neutral `Connector`, `Factory`, `Registry`, neutral reading/command types |
| Mock transport | `internal/robot/mock` | Hardware-free deterministic connector for tests and local development |
| Zenoh transport | `internal/robot/zenoh` | Pure-Go Zenoh client, CDR codecs, telemetry filters, request/reply and action invocation against a co-located ros2dds bridge |
| Configuration | `internal/config` | The `Robot` custom config section with Keeper hot-reload |
| Provisioning | `internal/provisioning`, `cmd/profilegen` | Offline capability-fragment composition, profile generation, and template conformance checks |
| Provisioning assets | `cmd/res/profiles`, `cmd/res/devices` | Capability fragments, generated profiles, and example device YAML |

The dependency rule is one-directional: `cmd` → `driver` → `robot`; transport
packages implement `robot` and register factories. No transport package may be
imported by `driver`, and `robot` must not import EdgeX modules.

## Request and event flow

1. The SDK loads profiles/devices and calls `Initialize`, then `Start`, which
   admits every provisioned device through the connector registry.
2. A connector streams `robot.Reading` batches via the injected `Emit`
   callback. The driver caches each reading and forwards profile-known
   resources to the SDK async channel, dropping a batch only when the SDK
   buffer stays full for five seconds.
3. Northbound GET commands return cached last values; never block on the
   transport. Plain writes become `robot.Command` values handed to the
   connector; the generic Goal, GoalQuery, and GoalCancel writes are routed
   to a connector's optional `robot.ActionConnector` contract, with every
   state change emitted back through the cached GoalStatus reading.
4. Device add/update/remove callbacks map 1:1 to connector
   create/replace/close; `ValidateDevice` constructs the connector (without
   connecting) so bad protocol properties fail before metadata admission.

## Current implementation state

The mock and Zenoh connectors, driver lifecycle, configuration hot-reload,
network-free unit tests, container build, and the full CI pipeline are in
place. The Zenoh connector is validated end-to-end on an arm64 reference
robot running ROS 2 Humble. Simulator-based acceptance and additional
message types are tracked for later milestones.
