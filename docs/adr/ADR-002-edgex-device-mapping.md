<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# ADR-002: EdgeX device mapping and telemetry model

- Status: Accepted
- Date: 2026-12-04
- Deciders: NereidRobot maintainers
- Related: ADR-001 (transport-neutral connector abstraction)

## Context

EdgeX device services model each southbound entity as a Device with a Device
Profile describing resources and commands. NereidRobot must fit one robot
(and its many topics, services, and actions in ROS 2 terms) into that model
without forcing synchronous GET requests to block on robot round-trips.

## Decision

- **One EdgeX device maps to one robot.** The device's `Robot` protocol
  properties carry the transport selector (`Kind`) and every transport-
  specific connection parameter. The service-level `Robot` configuration
  section holds only transport-neutral limits; it never contains endpoints.
- **One shared generic profile.** `nereid-robot-telemetry` defines the common
  resource surface (`Connected`, `BatteryPercent`, `State`, `PoseJSON`,
  `LastCommand`, writable `Command`). Vendor-specific profiles extend it
  later; connectors skip readings absent from the active profile instead of
  failing the event.
- **Async telemetry, cached reads.** Connectors stream readings through the
  SDK async values channel (mirroring NereidInference); the driver caches the
  latest value per resource. Synchronous GET commands return the cache and
  never block on the transport. Northbound emission is throttled per
  subscription by optional `MinIntervalMs` (rate cap) and `MinDelta`
  (change detection) protocol properties; both default to zero, meaning full
  pass-through. Filters apply only to emitted events — the read cache always
  tracks the newest sample — so a high-rate ROS topic stays available to
  local GETs without flooding core-data or the cloud platform. Writable
  resources map onto `robot.Connector.Write` and become ROS 2 service calls,
  action goals, or topic publishes inside the concrete connector.
- **Explicit provisioning, no discovery.** `Discover` is intentionally
  unimplemented: transport endpoints, namespaces, and credentials are
  deployment-specific, so devices arrive through provisioning files,
  core-metadata APIs, or northbound services such as NereidEdge.
- **Lifecycle hooks are authoritative.** `AddDevice`/`UpdateDevice`/
  `RemoveDevice` open, replace, and close connectors; an update always closes
  the old session before admitting the replacement.

## Consequences

- The device profile is the contract between connector output and EdgeX
  resource names; adding a resource requires a profile change and a connector
  change together, keeping schema drift visible in review.
- GET semantics are last-value caching, not on-demand polling; callers that
  need fresh values rely on the event stream or writable trigger resources
  added per vendor profile.
- Multi-robot isolation is the deployment's responsibility at the transport
  layer (DDS domain isolation or per-robot Zenoh namespaces), consistent with
  the NereidFleet Free Fleet reference topology.
