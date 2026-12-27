<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Agentic Foundation v0.0.1 — NereidRobot capability status and handoffs

Date: 2026-12-27 (Asia/Shanghai). This record is the NereidRobot receipt
for the cross-product Agentic Foundation v0.0.1 task. It states what is
implemented and unit-tested, what is template-only, and what is blocked by
real hardware or sibling-repository work. No patrol workflow, fleet
allocation, or cloud orchestration lives in this repository.

## Capability status

| Capability | Status | Evidence |
|---|---|---|
| `status.battery` (`BatteryPercent`, `Charging`) | Implemented, unit-tested | `robot-base` fragment; `Charging` read-only |
| `status.pose` (`StatusPose`, `PoseJSON`) | Implemented, unit-tested | `robot-base`/`robot-nav` fragments, odometry CDR decoder |
| `navigation.status` (`NavigationStatus`) | Implemented, unit-tested | `robot-nav` fragment; canonical `idle\|accepted\|executing\|succeeded\|failed\|canceled` mapping in `internal/capability` |
| `locomotion.velocity` | Implemented, unit-tested | `twist` write codec; SI bounds `[-2,2]` m/s, `[-pi,pi]` rad/s; differential-drive rejects nonzero `vy_mps` |
| `locomotion.stop` | Implemented, unit-tested | `LocomotionStop` resource; soft stop to zero `cmd_vel`, distinct from emergency stop |
| `navigation.goal` | Implemented, unit-tested | `PoseStamped` CDR golden vectors, `Navigation: true` binding, per-connector goal ownership |
| `navigation.cancel` | Implemented, unit-tested | Cancel by goal ID or active goal; `canceling` is telemetry, terminal state confirmed by get-result |
| `media.capture_still` | Implemented, unit-tested | `internal/media` producer (HTTP/command source, SHA-256, Artifact v1 manifest, ADR-0002 reference) |
| `media.record_clip` | Implemented locally, upload deferred | ffmpeg/external-command producer, 1..300 s bounds, local spool; cloud upload blocked on Link chunked upload |
| `emergency_stop` | Unsupported / unbound | No emergency-stop ROS 2 topic on the current Wheeltec chassis; profile resource only, no fake command advertised |

## Multi-robot topology

- The Zenoh `Namespace` protocol property is the sole key prefix source;
  `normalizeKey`/`joinKey` handle `bot1`, `bot2`, empty namespace, and
  leading/trailing slashes. Tests cover all four cases.
- `cmd/res/devices/wheeltec-bot1.zenoh.yaml.example` and
  `wheeltec-bot2.zenoh.yaml.example` are per-device examples differing only
  in device name and `Namespace`. One bridge namespace and one EdgeX device
  per robot; goal state is per-connector, never shared.
- The Nav2 action mapping in both examples stays commented until an action
  server is running. When enabled, set `Navigation: true` on exactly one
  mapping; the connector fails closed otherwise.

## Simulation and Fleet adapter

Chosen option: scripted sim adapter contract, not a namespaced Gazebo
rebuild. The vendored `m-explore` tree and the single-robot
`sim_stack.launch.py` are untouched, and the isolated
`ROS_DOMAIN_ID=47`, localhost-only boundary is preserved.

- `internal/robot/mock` implements `NavigationGoalConnector` with a
  deterministic `accepted -> executing -> succeeded` lifecycle and
  cancel-to-`canceled`, plus `IsNavigationAction` via the canonical action
  name. Fleet can run this adapter without Gazebo.
- Handoff to NereidFleet: use `internal/robot/mock` (Kind `mock`) or a
  device template with `Kind: zenoh` and a `Navigation: true` mapping;
  canonical goal/status/cancel semantics are defined by
  `internal/capability` and ADR-0003. Failure/timeout injection is
  available through the fake Zenoh session in
  `internal/robot/zenoh/*_test.go`.

## Docking / recharge spike

Result: **no-go for autonomous docking** on current evidence.

- `robot_red_flag` (dock IR marker) is exposed only as `StatusWord`;
  `robot_charging_flag` is a read-only `Charging` boolean. No verified dock
  action, service, or goal exists in the Wheeltec template or vendor
  evidence in this repository.
- Safe fallback: `navigation.goal` to a saved near-dock/start pose,
  `locomotion.stop`, then manual charger connection, recording `Charging`
  and IR status as evidence only. IR detection is not presented as
  autonomous docking.
- Owner decision needed: vendor dock action/service evidence, or a
  supervised chassis test that proves a dock goal.

## Real-hardware / field blockers

- Real Nav2 E2E is blocked by a recorded chassis motion fault (see
  `docs/development/benchmark-mission-roadmap.md`). No live-Nav2 claim is
  made; unit and fake-Zenoh tests prove encoding and state logic only.
- No physical camera was used; `media.capture_still` is verified with
  fake HTTP/command sources and codec tests only.
- No chunked/resumable upload exists in NereidLink/NereidEdge yet, so
  clip/rosbag/log artifacts remain in the local spool with a manifest.
  This is the blocking dependency for cloud artifact delivery.

## Cross-repository handoffs

- **NereidAgent**: capability IDs, request/response JSON, goal ID
  semantics, and canonical state mapping are in `internal/capability`
  and ADR-0003. `media.capture_still` request/response is
  `capability.ParseCaptureStill` / `MediaCaptureResult`; bytes never
  travel in EdgeX readings.
- **NereidFleet**: capability discovery, `navigation.goal`/`cancel`/
  `status` semantics, and the mock adapter contract above.
- **NereidEdge**: ADR-0002 reference event shape and staging URL
  behaviour; `internal/media` writes local manifests only.
- **NereidLink**: Artifact v1 manifest fields (`internal/artifact`) and
  the chunked-upload requirement for `video`/`rosbag`/`log` kinds.
- **NereidInference**: reusable still-capture resource/event; camera or
  frame-source ownership is not duplicated here.

## Verification

- `make test` — Go tests, lint (if installed), vet, fmt-check.
- `make conformance` — offline profile/template/codec gate.
- `python3 -m py_compile` on simulation launch scripts when touched;
  no Gazebo/Nav2 run was performed in this change.
