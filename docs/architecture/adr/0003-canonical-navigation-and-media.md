<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# ADR-0003: Canonical navigation encoding and media producer ownership

Date: 2026-12-27 (Asia/Shanghai). Status: Accepted.

## 1. Verdict

Canonical `navigation.goal` is encoded by the Zenoh connector as a real
`geometry_msgs/PoseStamped` CDR body (header frame_id, position, orientation
quaternion), never as three bare float64 values. Exactly one device-template
action mapping per device may set `Navigation: true`; that binding is the
only route to `SendNavigationGoal`/`CancelNavigationGoal`. Still and clip
production stays in the robot-side `internal/media` producer with a local
spool and Artifact v1 manifest; the EdgeX device service emits only bounded
ADR-0002 reference events and never proxies, transcodes, or uploads bytes.

## 2. Context

- The cross-product contract fixes canonical fields `x_m`, `y_m`,
  `theta_rad`, `frame` in `map` or `odom`, with yaw normalized to
  `(-pi, pi]`. Nav2 consumes `NavigateToPose` goals as `PoseStamped`, so a
  goal body without header frame_id and quaternion cannot be interpreted
  correctly by the action server.
- Generic `Goal`/`GoalQuery`/`GoalCancel` remain action-agnostic raw-CDR
  passthroughs. Binding `navigation.goal` by a hard-coded action name would
  leak vendor vocabulary into the connector and could route a goal to the
  wrong action server on a multi-action device.
- Media bytes, hashes, and upload state are owned by a robot-side producer.
  The device service must stay a control and reference plane, matching
  ADR-0002.

## 3. Decision

1. `encodeNavigationGoal` validates finiteness and the `map`/`odom` frame
   set, normalizes yaw, converts yaw to a unit quaternion, and writes the
   full `PoseStamped` CDR layout. `decodeNavigationGoal` is the inverse for
   golden-vector tests.
2. `parseAction` accepts an optional `Navigation` boolean. `parseConfig`
   rejects more than one `Navigation: true` mapping per device.
   `navigationMapping()` fails closed when no binding exists; `IsNavigationAction`
   reports the binding for driver-level `navigation.status` emission.
3. `CancelNavigationGoal` with an empty `goal_id` cancels the connector's
   most recent accepted navigation goal. State is per-connector instance,
   so one robot cannot cancel another robot's goal through shared state.
4. `internal/media` producers fetch from an HTTP snapshot or external
   command, validate image format and bounds, hash, and stage immutable
   `v<n>` spool files plus an Artifact v1 manifest. Clip production uses
   ffmpeg or an external command with the canonical 1..300 s bounds.
   Upload remains `local-spool`/`staged` until NereidLink/NereidEdge
   provide chunked, resumable upload; no cloud-upload completion is claimed.

## 4. Consequences

- Unit and fake-Zenoh tests prove CDR, state, and cancel semantics without
  hardware. Live Nav2 closure still requires a supervised simulated or
  chassis run; see the capability status record.
- Devices without a `Navigation: true` mapping must not advertise
  `navigation.goal`. The `Navigation` flag is template-owned, not inferred
  from the action name.
- Video is descoped from cloud upload in v0.0.1: the manifest and local
  spool are the handoff. NereidLink chunked upload is a blocking
  dependency for end-to-end clip delivery.

## 5. References

- `internal/robot/zenoh/action_cdr.go`, `action.go`, `action_properties.go`
- `internal/capability/capability.go` (canonical parse and state mapping)
- `internal/media/producer.go`, `internal/artifact/manifest.go`
- `docs/development/agentic-foundation-v0.0.1.md` (capability status and
  cross-repository handoffs)
