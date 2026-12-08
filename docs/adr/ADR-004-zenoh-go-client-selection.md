<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# ADR-004: Zenoh Go client selection

- Status: Accepted
- Date: 2026-12-08
- Deciders: NereidRobot maintainers
- Related: ADR-001 (transport-neutral connector abstraction), ADR-003
  (co-located container deployment)

## Context

ADR-001 planned a "pure-Go Zenoh client" for the M1 connector and assumed
one existed. A feasibility spike before implementation checked that
assumption against the actual ecosystem:

1. **Official `eclipse-zenoh/zenoh-go` v1.10.2 is a cgo binding** to
   `libzenohc` (28 source files contain `import "C"`). Adopting it breaks
   the `CGO_ENABLED=0` static Alpine image, requires the native library in
   both build stages, and reintroduces the cross-compilation toolchain
   problem ADR-001 explicitly rejected for DDS.
2. **`github.com/shabunin/tiny-zenoh-go` v0.1.3** is a from-scratch pure-Go
   Zenoh implementation: standard-library-only core, protocol version
   `0x09`, explicitly interop-tested by its authors against `zenohd`
   1.10.2 — the exact release of our bridge. It is early (v0.1.x, no
   production users, unaudited) and dual-licensed `EPL-2.0 OR Apache-2.0`;
   we consume it under Apache-2.0.
3. **Zenoh REST plugin** would keep Go dependency-free over plain HTTP, but
   the bridge image ships no REST plugin, so it requires an extra
   `zenohd` sidecar container and adds an HTTP hop; reserved as a fallback.

### Spike evidence (development harness, bridge 1.10.2)

- A `CGO_ENABLED=0` static binary opened a client session to
  `tcp/127.0.0.1:7447` with multicast scouting disabled.
- Subscriber on `chatter` received 61 CDR-serialized samples in 12 s from a
  `ros2 topic pub` talker; payload inspection confirmed standard CDR
  encapsulation (`00 01` LE header, length-prefixed string).
- Reverse path: a hand-built CDR `std_msgs/String` published with `Put`
  arrived intact at `ros2 topic echo` inside the ROS 2 container.
- No changes to the Dockerfile, Makefile, or the static build were needed.

## Decision

- Implement the M1 connector (`internal/robot/zenoh`, `Kind: zenoh`) on
  `github.com/shabunin/tiny-zenoh-go`, keeping `CGO_ENABLED=0` and the
  existing Alpine multi-arch image unchanged.
- The dependency stays fully behind the `robot.Connector` seam. If the
  library proves unsuitable, only this package is replaced; the driver,
  profiles, deployment, and tests do not move. This is the principal
  mitigation for its v0.1 maturity.
- CDR codecs live inside the connector package, hand-written only for the
  message types actually mapped onto device resources (starting with
  `std_msgs/String`, `std_msgs/Bool`, 32/64-bit numerics, and
  `nav_msgs/Odometry` → `PoseJSON`). No ROS message codegen, no cgo.
- Attribution is added to NOTICE per the Apache-2.0 option of the
  dependency's dual license.
- Network interop tests are a separately gated acceptance suite using
  `dev/ros2/`; the default `make test` stays hardware- and network-free and
  exercises only property parsing, CDR codecs, and mapping logic.
- The cgo official binding and the REST sidecar remain documented
  fallbacks, not parallel implementations.

## Consequences

- ADR-001's pure-Go, static-binary constraint holds; its text never named a
  specific library, so no reversal is needed, only this selection record.
- We accept supply-chain risk on a young library: pinned version, reviewed
  dependency (stdlib-only core, small audit surface), and the Connector
  seam as exit route.
- The connector owns ROS message evolution: a new mapped message type means
  a new codec and a profile resource together, per ADR-002's drift rule.
- Reconnect behavior relies on the library's background retry plus our own
  session-state reporting through the `Connected` resource; reconnect
  validation belongs to the M1 acceptance suite.
