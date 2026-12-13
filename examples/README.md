<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Extension model examples

Three onboarding paths, ordered from cheapest to most expensive. Pick the
first path that fits; never start at L2 when L0 or L1 is enough. The
binding decision record is
[ADR-0001](../docs/architecture/adr/0001-three-layer-extension-model.md),
including the sidecar wire contract v0.1.

| Path | Directory | What changes | Language | Service rebuild? |
|---|---|---|---|---|
| L0 configuration | `l0-config/` | one device YAML document | none | no |
| L1 in-process connector | `l1-connector/` | one Go package implementing `robot.Connector` | Go | yes, compiled in |
| L2 out-of-process sidecar | `l2-sidecar/` | one independent process/container | any (Python here) | no |

Decision rule:

1. The robot speaks Zenoh/ROS and every message type has a codec: use L0.
2. A new transport protocol is needed but it has no robot behavior inside:
   use L1 and register one connector kind.
3. Only a foreign-language SDK exists, or the protocol embeds control
   behavior (heartbeats, mode handshake, safety state machine): use L2. The
   sidecar translates to standard Zenoh keys and CDR payloads, so the device
   service cannot tell its traffic apart from a native ROS 2 robot.

Hard rules shared by every path:

- resource names stay neutral; vendor topic and message names live only in
  the device template (L0) or the sidecar (L2);
- no dynamic code loading, plugin upload API, or embedded script runtime is
  added to the service;
- every example stays hardware- and network-free in tests.
