<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# ADR-0001: Three-layer robot extension model and sidecar contract v0.1

Date: 2026-12-13. Status: Accepted.

## 1. Verdict

Onboarding each new robot kind follows three extension layers, applied in
order: **config before code, in-process before sidecar**. The device service
runs no plugin runtime, no embedded Python or script engine, and no
self-built IPC bus. Foreign-language protocol adapters and all robot
behavior live in an out-of-process sidecar whose only northbound contract
is the standard Zenoh keyspace and CDR payloads.

## 2. Context

NereidRobot must admit heterogeneous robots (differing middleware, private
binary protocols, kinematics) while staying a generic EdgeX device service
(see `../scope.md`). The eKuiper extension catalogue was evaluated as a
candidate model and rejected on evidence:

- Go native plugins (`.so`) are officially documented as hard to use on
  Alpine Linux; our image is Alpine/musl, plugins cannot be unloaded, and
  they are toolchain-locked to the exact Go version and build flags.
- Portable plugins require a platform-grade subsystem (installer with RCE
  exposure, process supervision, plugin registry, version negotiation),
  which is a product of its own with no external plugin consumer today.
- Wasm and script plugins only cover function points, not connectors;
  connectors need sockets, framing, and lifecycle management.
- A nanomsg bus or any self-built IPC channel would add a second transport
  and duplicate the reliability, discovery, and supervision Zenoh already
  provides; it is rejected.

A working baseline already exists: WP-01/05/06 made telemetry, writes, and
actions purely data-driven at the transport level, and 1.10.2
zenoh-bridge-ros2dds exposes ROS topics, services, and actions on Zenoh
without any ROS runtime inside the Go service (see
`../../development/wp05-zenoh-action-spike.md`).

## 3. Decision

### 3.1 The three layers

| Layer | Mechanism | When chosen | In-repo footprint |
|---|---|---|---|
| L0 config-only | YAML mapping template + capability fragment + existing codecs | A robot speaking standard ROS messages reachable through the bridge | `cmd/res/devices/*.yaml`, optional profile fragment |
| L1 in-process connector | Go type implementing `robot.Connector`, compiled into the service | A new transport or connector kind (for example a future native UDP kind), Go-only | `internal/robot/<kind>/` |
| L2 out-of-process sidecar | Separate process (Python, etc.) translating a private protocol to Zenoh keys + CDR | Private binary protocols, foreign-language SDKs, or any robot behavior (heartbeat, mode handshake) | None in this repo; reference demo in `examples/l2-sidecar/` |

Selection rules:

1. Try L0 first. Most ROS 1/2 robots need no code at all.
2. If L0 cannot express the transport but the protocol can be handled in
   Go, add an L1 connector. No connector special-cases a vendor; vendor
   specifics stay in mapping templates.
3. If the robot requires a private binary protocol, a vendor SDK in another
   language, or any real-time/behavior loop, put it in an L2 sidecar. The
   device service binary is never modified for it.
4. Foreign languages and robot behavior are never compiled into the
   service. They are sidecar-only.

### 3.2 Sidecar contract v0.1

A sidecar is indistinguishable from a native ROS 2 node after the Zenoh
boundary:

- **Key convention:** `<namespace>/<topic>`, for example `bot1/battery`,
  matching bridge 1.10.2 keys (no leading slash; keyexprs reject one).
- **Payload:** plain CDR starting with the four-byte little-endian
  encapsulation header `00 01 00 00`; alignment is relative to the body
  start. The sidecar produces bytes the service's registered codecs decode
  unchanged.
- **Health:** a liveliness token on
  `<namespace>/adapter/<adapter-name>` (PUT on startup, DELETE on shutdown);
  no custom heartbeat protocol and no heartbeat resource.
- **Scope of v0.1:** telemetry publication and the liveliness token.
  Service/action exposure from a sidecar is not contracted yet; if needed,
  it reuses the WP-05 queryable and action CDR patterns in a later contract
  revision.
- **Distribution and lifecycle:** OCI image through the registry, run as
  its own container (host network where a local UDP protocol requires it,
  otherwise bridge networking to the router endpoint). For disk-constrained
  hosts, systemd plus a language virtualenv is the documented fallback.
  Distribution never uses a plugin manager or an upload API.
- **Safety:** sidecars own protocol-level safety/heartbeat loops locally;
  the service never publishes a non-zero velocity on its own initiative.

### 3.3 Future option, not a current build

If a real third-party no-rebuild extension requirement appears,
hashicorp/go-plugin over gRPC remains a documented fallback. Its interface
would reuse `robot.Connector`, and it would be introduced by a new ADR
superseding the relevant parts of this one.

## 4. Consequences

- Admitting a standard ROS robot is a config review; admitting a private
  protocol is a sidecar image, not a service release.
- The service binary remains small, static, and musl-compatible; no dynamic
  loading and no language runtime embedded.
- A sidecar failure shows up as liveliness expiry and stale cache, reusing
  the Connected-resource story instead of new health plumbing.
- Contract drift risk moves to the wire: the CDR/key conventions in 3.2
  must stay pinned by byte-level tests on both sides. The L2 demo's
  end-to-end run (section 5) is the reference.
- Rejection means deliberately not building installer/supervision/registry
  machinery until a consumer exists; this is scope discipline, not a
  missing feature.

## 5. Evidence and references

- L0 conformance demo: `examples/l0-config/` (real profile + codec gate).
- L1 connector demo: `examples/l1-connector/` (full `robot.Connector`).
- L2 sidecar demo: `examples/l2-sidecar/` (UDP to Zenoh+CDR, byte-level
  unit tests). On 2026-12-13 its process entry point was exercised
  end-to-end against real Zenoh 1.10.2 (same release as the deployed
  bridge): one vendor frame appeared as `bot1/battery`
  (`0001000057000000`) and `bot1/heading` (`000100000000c03f`); the
  captured bytes decode through the Go `decodeInt32`/`decodeFloat32` to
  87 and 1.5; liveliness emitted PUT then DELETE under SIGTERM with exit
  zero; malformed datagrams are skipped without crashing.
- Transport and action facts: `../../development/wp05-zenoh-action-spike.md`.
- Scope rules that constrain all three layers: `../scope.md`.
