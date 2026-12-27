<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Benchmark mission roadmap: map-to-nav vertical slice on wheeltec

Date: 2026-12-14; updated 2026-12-17. Status: active.

## 1. Purpose

The platform has accumulated horizontal capabilities (scalar and sensor
codecs, generic actions, capability profiles, conformance gate) without a
single end-to-end mission proving every layer contract against real
hardware. This document governs one vertical slice, executed on the
wheeltec reference unit, that exercises the full chain:

```text
mapping with corrected heading
  -> generic map lifecycle commands
  -> local staging and asset reference event
  -> NereidEdge pull and object storage upload
  -> navigation to a point on the released map
  -> capture and return
```

When this slice passes, admitting another robot (for example the Lite3
quadruped over its UDP sidecar) must reuse every platform layer unchanged;
only the robot-side implementation track is replaced.

## 2. Two tracks and one meeting point

Every item is labeled so middleware-neutral contracts never absorb ROS 2
vocabulary:

- `[contract]` lives in this repository or a cross-repo contract document.
  It is middleware-neutral, testable offline, and changes only through
  additive, reviewed pull requests.
- `[wheeltec]` is a ROS 2 implementation detail for the reference unit. It
  lives in the local-only `deploy/robot/ros-stack/` workspace (excluded via
  `.git/info/exclude`), is synced to the robot as plain files, and never
  enters the public repository.
- The meeting point is the end-to-end mission in stage 6. The Lite3 later
  reuses the same meeting point with a sidecar instead of ROS 2 nodes.

The seam is valid only if both robots satisfy the same resources, events,
and acceptance criteria with no device-service change. A contract item
that names a ROS topic, message type, or node is a layering defect.

## 3. Stages and acceptance gates

A stage starts only after the previous gate passes. Every gate failure
stays in its stage; later work does not paper over it.

### Stage 0 - Baseline measurement `[wheeltec]`

A read-only logger records, with timestamps: gyroscope z angular velocity,
wheel-odometry yaw, and the map-to-odom correction angle from TF when a
map frame exists.

Gate: a stationary 60 s sample quantifies bias and noise density, and
three remote-operated clockwise plus three counter-clockwise 360 degree
turns quantify wheel-yaw error against the integrated gyroscope. The map
acceptance criterion (resolution, closure tolerance, minimum feature
distribution) is written down before any new map is accepted.

### Stage 1 - Gyro-assisted state estimation `[wheeltec]`

A drop-in replacement for the current odometry-to-TF bridge: stationary
bias estimation with runtime re-zeroing, yaw integrated from bias-corrected
gyroscope z on IMU stamps, position integrated from wheel linear velocity
rotated by the gyroscope heading. Frame names and the planar TF contract
(`odom_combined -> base_footprint`) are unchanged, so downstream nodes are
unaware of the switch.

The estimation core is a pure Python module with no rclpy dependency and
stdlib unit tests on captured fixtures; the ROS node is a thin wrapper.
The old bridge and its unit remain installed for one-command rollback.

Gate: the same route driven in stage 0 is repeated; the 360 degree heading
error and map closure error improve against the recorded baseline by a
threshold defined from the stage 0 numbers, with no regression in straight
lines.

### Stage 2 - Mapping productization `[wheeltec]` + `[contract]`

`[wheeltec]` a mapping commander node wraps the slam_toolbox
start/stop/save lifecycle behind standard ROS 2 services, writes PGM/YAML
into a versioned directory matching the asset ADR key convention, and
enforces mutual exclusion between SLAM and navigation so both never own
the map frame at once.

`[contract]` the generic map lifecycle is three neutral commands
(MapStart, MapStop, MapSave) plus the map asset reference event shape
defined in ADR-0002. No ROS concept appears in the resource names.

Gate: one generic command produces a reproducible versioned map directory
with sha256 and size metadata; repeated runs never overwrite a version.

### Stage 3 - Navigation readiness `[wheeltec]`

Nav2 parameters (AMCL consuming the filtered scan, odom frame
`odom_combined`, base frame `base_footprint`, footprint and inflation),
CycloneDDS RMW pinned in the unit environment (the WP-05 hard rule for
action reachability), and a systemd unit with the same SLAM/navigation
exclusion as stage 2.

Gate: localization converges on the released map and survives a
remote-operated full loop without pose loss. No autonomous goal is sent in
this stage.

### Stage 4 - Platform contract implementation `[contract]`

In this repository, fully offline under TDD: the map lifecycle resources,
the thin asset reference codec (storage key, staging URL, size, sha256,
content type), profile and template entries, and conformance coverage. No
map bytes ever cross the readings path.

Gate: `make test` stays network-free and green; the reference event
schema is validated byte-for-byte; the conformance gate accepts the
updated template.

### Stage 5 - End-to-end map storage `[contract]` + `[wheeltec]`

The robot stages files locally and reports the reference event; the
device service forwards it without caching large payloads; NereidEdge
pulls from the staging URL, uploads to object storage with credentials
held only there, and finalizes the storage key. If NereidEdge is not
ready, a hash-checking pull script stands in so the slice is not blocked.

Gate: one real run completes the full path and the downloaded object
matches the robot-side sha256 exactly.

### Stage 6 - Navigation mission closure `[contract]` + `[wheeltec]`

The template enables the action block and the stored profile is extended
additively to the full resource set. With a human holding the factory
remote, the first NavigateToPose goal is sent through the generic action
channel, followed by a capture trigger and a return goal. Action state is
visible northbound through the cached GoalStatus reading.

Gate: one complete mission succeeds end to end; this also closes the
live generic-action verification that has been blocked on navigation
bring-up.

## 4. Standing rules

- Motion safety: no benchmark generic-action mission velocity before stage 6,
  and even there a human holds the safety remote. Separately, local supervised
  frontier experiments require a fresh session-specific authorization, hard
  speed/fence/time limits, cancellation on invalid pose or lost services, and
  a human holding the remote. The service itself never publishes a non-zero
  velocity on its own initiative; selecting a mode is not motion authorization.
- Rollback: every robot-side change keeps the previous unit or node and a
  documented switch-back path; metadata snapshots follow the existing
  `backup-YYYYMMDD/` pattern on the robot.
- Layering: fusion, mapping, and navigation behavior never enters this
  repository. A new platform resource is accepted only with a codec or
  connector mechanism already behind it.
- Hardware-free tests: repository test policy is unchanged. Robot-side
  pure logic is unit tested with the standard library; anything needing a
  live ROS graph runs only in a supervised session.

## 5. Status

| Stage | State | Evidence |
|---|---|---|
| 0 | gate passed | stationary 60 s: bias -0.0003934 rad/s, corrected replay 0.011 deg/60 s; six scripted turns: mean slip 13.33 deg, max 33.12 deg, and the structural finding that chassis /odom heading is frozen during rotation (STM32 reports zero angular velocity); map acceptance criteria written; all evidence in local-only ros-stack docs |
| 1 | gate passed | gyro service active; stationary drift 0.017 deg/20 s; per-turn TF vs gyro mean 0.083 deg / max 0.189 deg; straight gate: lateral 0.058 m, trajectory divergence 0.04%, and the node exposed a real 4.55 deg curve the wheel bridge hid (wheel reported 0.53 deg); evidence in local-only ros-stack stage-1 doc |
| 2 | robot-side gate passed | mapping commander with MapStart/Stop/Save, immutable ADR-0002 versions v1-v5 with verified sha256 manifests, explicit TRANSIENT_LOCAL capture, SLAM/navigation exclusion; 39 stdlib tests; incident where mapping killed gyro odometry root-fixed in unit dependencies; contract-side resources deferred to stage 4 |
| 3 | blocked by chassis motion fault | nav2 stack runs under pinned CycloneDDS with filtered scan, full TF chain and all nine action servers verified, bidirectional SLAM/nav exclusion and clean stop/start cycle; on 2026-12-17 an operator-selected initial pose and two short guarded forward steps produced AMCL updates but not tight covariance, then turn/forward commands stopped yielding odometry feedback; topic recording ruled out zero-speed contention, and a chassis-node restart restored serial/odom but not motion; Nav2 and sensors are stopped, token absent, and onsite e-stop/remote/motor-power inspection is required before any further motion; no full loop or factory-remote test has passed; evidence in local-only stage-3 doc |
| 4 | contract gate passed (offline) | added neutral robot-map capability with MapStart/MapStop/MapSave/MapAsset; validated ADR-0002 reference codec with bounded events, strict immutable storage keys, SHA-256/size/URL checks and canonical byte output; trigger service writes check robot success messages; wheeltec template and generated profile updated; `make test` and `make conformance` green; no map bytes enter readings |
| 5 | robot staging verified; Edge upload blocked | trusted-manifest hash/size pull verifier plus live MapSave/MapAsset publication and one-hour capability-URL HTTP staging; stationary `nav/v6` service lifecycle received two events and both LAN downloads matched size/SHA-256; NereidEdge has no asset consumer, S3 uploader, durable retry queue, or completion protocol, so full object-storage byte-for-byte gate remains pending; `nav/v6` is only a smoke map; evidence in local-only stage-5 doc |
| 6 | not started | generic action channel merged; live verification pending |

Supervised frontier exploration is a separate mapping/navigation safety track,
not a pass for stage 3 or stage 6. On 2026-12-16, `room-20261216-04` kept its
single goal latched and stayed within final speed and fence limits, but the
goal aborted amid TF timing warnings and global-planning failures. The SLAM
start cell remained marked occupied after Nav2 was stopped although the
operator reported clear floor; the cause is unresolved. The robot was powered
off. A lighter RPP/local-odom-frame configuration and explicit wait-only
behavior trees passed the isolated Gazebo stationary gate on 2026-12-16,
including known-free start, lifecycle, costmap and representative path checks.
A separately authorized simulation session, `sim-20261216-01`, then sent one
fixed `(1.00, 0.00)` goal; Nav2 succeeded, the guard did not trip, and the final
command samples were zero. No frontier agent or second goal ran. These results
do not validate the changes on the robot, frontier selection, or its occupied
start cell. See the local-only `first-room-exploration.md`,
`evidence/room-20261216-04/`,
`evidence/gazebo-stationary-20261217-004125/`, and
`evidence/gazebo-single-goal-sim-20261216-01/` before requesting another motion
session.

On 2026-12-17, the real start-cell failure was reproduced and then relieved
twice by temporarily disabling the vendor `90°–270°` rear-lidar mask. Known-free
start and three representative no-motion path checks passed after both fresh
SLAM/Nav2 starts. A separately authorized one-goal session,
`room-20261217-01`, then reached `(0.50, 0.50)` with one goal, no guard trip,
and zero final command samples. The journal still contains five RPP
collision-ahead events, costmap clearing, one wait, and one control-action
acknowledgement timeout. No frontier agent or retry ran. The original lidar
mask was restored afterward pending analysis of near-field rear returns. This
is a successful bounded fixed-goal result, not a frontier-readiness pass and
not stage 3 or stage 6 closure. Evidence is under the local-only
`evidence/real-return-20261217/` and `evidence/room-20261217-01/` directories.

Later on 2026-12-17, stage-3 initial alignment used an offline map/scan match
as a hypothesis and two short forward steps. AMCL updated but covariance
remained broad. Subsequent guarded turn commands were published on both
`/cmd_vel` and `/cmd_vel_nav` without angular odometry response; after a
bringup restart restored serial/odom, a forward command that had worked
earlier also produced no motion. All automated attempts stopped. The robot
requires onsite emergency-stop, remote/mode, motor-power, wiring, and
obstruction checks, possibly including a chassis power cycle. This hardware
fault does not revoke the earlier bounded fixed-goal evidence, but it leaves
stage 3 and all later autonomous-motion gates open. See
`evidence/stage3-localization-20261217-01/` and the stage-3 readiness doc.

On 2026-12-17, stationary stage-5 work separately verified the robot-side
producer: a systemd ordering cycle in generic MapStart was fixed, then
MapStart/MapSave/MapStop created `nav/v6`, two real MapAsset events were
received, and both PGM/YAML downloads from the development machine matched
their manifest size and SHA-256. No motion was commanded and `nav/v6` is only
a small smoke map. NereidEdge still lacks the consumer, object-store upload,
durable retry, and completion path, so the full stage-5 gate remains open.
See the local-only `stage-5-map-transfer.md` and
`evidence/stage5-transfer-20261217-01/`.
