<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Robot integration development work plan

Date: 2026-12-10.

This is the development-facing classification of the robot integration
program. The unit of classification is a **work package (WP)**: a shippable
change with concrete files, explicit dependencies, and hardware-free tests.
Robot morphology (see `../../robots/robot-class-integration.md`) is only an
input to prioritization; it is not the organizing unit of development. The
question this document answers is: what code do we write, in what order, and
which robot classes does each piece unblock.

## 1. Code layers a work package can touch

| Layer | Location | Nature |
|---|---|---|
| CDR codecs | `internal/robot/zenoh/cdr.go`, `cdr_test.go` | pure functions, byte-in/value-out, fully unit-testable |
| Codec registry and schema | `internal/robot/zenoh/properties.go`, `properties_test.go` | codec names, validation, mapping parsing |
| Connector behavior | `internal/robot/zenoh/connector.go`, `filter_test.go` | sessions, filters, write path |
| Neutral contract | `internal/robot/types.go` | transport-neutral readings/commands; changed only under the additive rule |
| EdgeX profile and provisioning | `cmd/res/profiles/`, `cmd/res/devices/` | resource surface and vendor mapping templates |
| Robot-local stack | `deploy/robot/ros-stack/` (local-only, never pushed) | ROS 2 nodes, systemd, nav2 configs |
| Architecture decisions | `docs/architecture/adr/` (new) | ADRs for cross-repo contracts |

Rules every package inherits:

- `make test` stays hardware- and network-free; no test may require a robot,
  a bridge, or DDS.
- New codecs are registered additions; connector control flow is not modified
  to special-case a vendor.
- ROS topic names and message details live only in vendor mapping templates,
  never in profile resources or the neutral contract.
- Contract changes are additive: new resources or optional fields only, never
  a semantics change to an existing resource.
- English-only comments, SPDX headers, no git commits unless explicitly asked.
- The scope boundary in `../architecture/scope.md` is binding. Packages that
  implement robot behavior are tracked as robot-side context only and are not
  deliverables of this repository, even when recorded here for interface
  planning.

### 1.1 Scope classification

| Package | Classification |
|---|---|
| WP-01 scalar codecs and safety resources | service deliverable |
| WP-02 structured sensor codecs | service deliverable |
| WP-03 6-DOF pose contract extension | service deliverable |
| WP-04 media bypass and binary asset codecs | service deliverable |
| WP-05 generic ROS action client support | service deliverable |
| WP-06 capability profiles and vendor templates | service deliverable |
| WP-07 robot-side heartbeat commander | robot-side context, not delivered here |
| WP-08 map and media asset ADR | service deliverable (documentation) |
| WP-09 nav2 bring-up and SLAM/nav switch | robot-side context, not delivered here |
| WP-10 IMU gyro-only validation logger | robot-side context, not delivered here |
| WP-11 Lite3 transport interop verification | integration fieldwork, context |
| WP-12 UDP connector kind (conditional) | service deliverable |
| WP-13 onboarding conformance checker | service deliverable |

Robot-side packages stay in this plan only because their interface
requirements (topics, rates, action types, command contracts) determine what
the generic service must carry; the service never implements them.

### 1.2 Reference integration bundles

The packages are validated end to end through at most two reference
integrations defined in `../architecture/reference-integrations.md`: RI-1
(wheeltec, class 1, low risk) and RI-2 (Lite3, class 2, recon-gated). A
reference case is a bundle of service deliverables plus an evidence
document; its in-repository footprint is one vendor mapping template and
one runbook, never robot-behavior code.

## 2. Work package catalog

### WP-01 Scalar codec expansion and safety resources

- Goal: consume the wheeltec Int8/UInt8 status topics already observed live
  (charging flags, alarm/status words) and add the first non-twist write
  resources (mode, emergency stop).
- Scope:
  - `cdr.go`: add `u8`/`i8`/`u16`/`i16` reader primitives with correct CDR
    alignment (1 and 2 bytes) and matching decoders; add Bool and Int32
    encoders next to the existing string/twist encoders.
  - `properties.go`: register `int8`/`uint8`/`int16`/`uint16` read codecs and
    `bool`/`int32` write codecs. Small integers widen to `ValueTypeInt32`,
    mirroring the established Float32-to-Float64 widening, so the neutral
    type surface in `types.go` does not grow.
  - `cmd/res/profiles/device.robot.telemetry.yaml`: add `Charging` (Bool),
    `StatusWord` (Int32), `OperatingMode` (String/Int32), `EmergencyStop`
    (writable Bool).
  - `cmd/res/devices/wheeltec-bot1.zenoh.yaml.example`: bind the live
    wheeltec topics to the new resources.
- Dependencies: none.
- Tests: CDR byte-vector table tests for each primitive including alignment
  and truncation; registry validation tests for unknown/known codec names;
  write encoder round trips. All network-free.
- Unblocks: class 1 immediately; provides the e-stop/mode pattern classes 2,
  3, and 5 reuse.
- Size: S.

### WP-02 Structured sensor codecs (Imu, Range, JointState)

- Goal: decode the fixed-layout sensor messages the fleet already publishes.
- Scope:
  - `cdr.go`: `sensor_msgs/Imu` (header, orientation quaternion, angular
    velocity, linear acceleration, covariances skipped via bounds-checked
    skips), `sensor_msgs/Range`, and `sensor_msgs/JointState`.
  - JointState introduces CDR **sequence** support (uint32 length prefix plus
    element alignment), the first variable-length reader capability; build it
    as a reusable primitive, not a one-off.
  - All outputs stay behind `MinIntervalMs`; high-rate legged streams are not
    forwarded raw.
- Dependencies: none for Imu/Range; JointState needs the sequence primitive.
- Tests: captured-payload byte fixtures, truncation and bad-header cases.
- Unblocks: class 2/3 IMU and balance telemetry; class 4 arm joint state;
  wheeltec ultrasonic Range topics as a bonus.
- Size: M.

### WP-03 6-DOF pose contract extension

- Goal: represent full attitude without breaking the planar contract.
- Scope:
  - New profile resource `Pose6DOFJSON`
    (`x,y,z,roll,pitch,yaw`); existing `PoseJSON`
    (`x,y,theta`) is untouched and remains the wheeltec resource.
  - A state/odometry decoder variant that emits the new document; the
    connector delta filter gains a 6-DOF comparator alongside the planar one.
- Dependencies: Lite3 recon facts (actual state topic and rates) before the
  vendor template is written; the codec itself can be built against the
  documented `RobotStateUpload` layout.
- Tests: decoder fixtures, filter comparator tests, contract test asserting
  PoseJSON semantics are unchanged.
- Unblocks: classes 2, 3, 5. Class 1 never needs it.
- Size: M.

### WP-04 Media bypass and binary asset codecs

- Goal: move Image and OccupancyGrid payloads off the readings path, which
  cannot carry multi-megabyte binaries.
- Scope:
  - Capture/MapSave trigger resources that produce an object-storage
    reference plus a small EdgeX metadata event; the robot never holds cloud
    credentials (NereidEdge does).
  - Thin reference codecs (storage key, size, hash, content type), not full
    Image/OccupancyGrid decoders.
- Dependencies: WP-08 (the asset ADR defines the reference event shape).
- Tests: reference schema and metadata event tests; binary transfer itself is
  validated in hardware-in-the-loop, not unit tests.
- Unblocks: photo mission and map upload for every class; PCD assets reuse
  the same mechanism later.
- Size: L.

### WP-05 Generic ROS action invocation support

- Goal: give the connector a generic capability to invoke ROS actions
  (goal, result, cancel), independent of any robot behavior.
  `nav2_msgs/NavigateToPose` is only the first expected consumer;
  `control_msgs/FollowJointTrajectory` and any other action are the same
  mechanism, with action names and types confined to mapping templates.
- Scope:
  - Feasibility spike first: verify tiny-zenoh-go and the ros2dds bridge
    expose ROS services/actions as Zenoh queryables from the Go client.
    Outcome recorded in `wp05-zenoh-action-spike.md` (2026-12-12): live
    end-to-end proof on the wheeltec unit succeeded via a CDR AddTwoInts
    call over Zenoh; transport risk is retired, with a CycloneDDS RMW
    deployment rule for service/action hosts. Connector mechanism
    implemented 2026-12-13; see section 6.3 for scope and open boundaries.
  - Extend the neutral `Connector` contract with an action-oriented call
    (goal handle, result, cancel) behind the existing transport boundary;
    pub/sub Write stays unchanged.
  - Generic goal/result resource shape and failure surfacing, with no
    nav2-specific vocabulary in the neutral contract.
- Dependencies: spike outcome; WP-01 safety resources (e-stop must exist
  before any remote navigation).
- Tests: contract and serialization tests with a fake queryable; no live DDS.
- Unblocks: the navigate-photograph-return mission on class 1/2/3 and all
  trajectory work on class 4/5.
- Size: L.

### WP-06 Capability profiles and vendor templates

- Goal: replace the single growing profile with composable capability
  profiles and per-vendor mapping templates.
- Scope:
  - Split resources into `robot-base` (connectivity, battery, state,
    e-stop), `robot-nav`, `robot-camera`, later `robot-legged`,
    `robot-arm`. A device declares the set it implements.
  - Vendor templates under `cmd/res/devices/`: wheeltec first (WP-01
    output), Lite3 only after recon.
- Dependencies: follows the codec packages so profiles only contain resources
  that actually have codecs.
- Tests: profile/template schema validation and conformance checks
  (topic-existence and codec-match rules run offline against YAML).
- Unblocks: multi-vendor admission without core changes.
- Size: M.

### WP-07 Robot-side heartbeat commander (local ROS stack)

- Goal: own the real-time command loop for heartbeat-driven robots so EdgeX
  only sends intended targets.
- Scope: a ROS 2 node in `deploy/robot/ros-stack/` that sustains the >=20 Hz
  velocity stream and >=2 Hz heartbeat, performs the navigation-mode
  handshake, watches the 250 ms timeout, and exposes stand/sit and
  emergency-stop topics. No equivalent is needed for wheeltec.
- Dependencies: WP-01 resource pattern; Lite3 recon confirming topic names
  and mode handshake.
- Tests: Python unit tests with a fake publisher; timing loop validated on
  hardware only.
- Unblocks: safe remote motion for classes 2, 3, 5.
- Size: M.

### WP-08 Map and media asset ADR

- Goal: fix the cross-repo contract for maps and photos before code is
  written against it.
- Scope: ADR under `docs/architecture/adr/` covering site-level asset paths
  (`maps/<site>/<floor>/<map>/v<n>/`), PGM/YAML and PCD as both first-class
  map formats, metadata event plus object-storage reference, credential
  ownership in NereidEdge, and RTSP as an acquisition mode alongside ROS
  Image topics.
- Dependencies: none; writing only.
- Unblocks: WP-04 and the map-upload half of the photo mission.
- Size: S.

### WP-09 nav2 bring-up and SLAM/nav switch (local ROS stack)

- Goal: run AMCL against the released `map_rerun` grid without colliding
  with SLAM.
- Scope: nav2 params (`odom_combined`, AMCL on `/scan_filtered`, footprint
  and inflation), a switch script enforcing that SLAM and nav2 never run
  together, systemd integration alongside the existing mapping target.
- Dependencies: none in the Go repo; robot work only.
- Tests: config lint and script shellcheck; validation on the robot.
- Unblocks: class 1 navigation half of the photo mission.
- Size: M.

### WP-10 IMU gyro-only validation logger (local ROS stack)

- Goal: settle the heading-drift question before any fusion redesign.
- Scope: read-only long-duration logger capturing gyro-z and stationary yaw
  jumps; analysis note feeding the future gyro-only fusion design (relative
  angular rate only, never absolute yaw).
- Dependencies: none.
- Size: S.

### WP-11 Lite3 transport interop verification

- Goal: decide DDS versus UDP with evidence, no production code.
- Scope: execute the recon checklist in
  `~/nereid-local-assets/lite3/2026-12-11-recon-checklist.md`, capture ROS
  version/RMW/domain/topic inventory/TF tree, test Humble-to-Foxy DDS
  reachability, and record the result in `../../robots/lite3/lite3-integration.md`
  section 9.
- Dependencies: physical unit.
- Size: S (one session).

### WP-12 UDP connector kind (conditional)

- Goal: ROS-independent fallback for Lite3 only if WP-11 proves DDS
  interoperation unusable.
- Scope: new `internal/robot/<udp>/` package implementing the documented
  vendor UDP protocol behind the same `robot.Connector` contract; the core
  and profiles do not change.
- Dependencies: WP-11 outcome; WP-01/03 patterns.
- Size: L. Not scheduled unless triggered.

### WP-13 Onboarding conformance checker

- Goal: automate the seven-step onboarding gate from the class taxonomy
  document.
- Scope: offline CLI/checks validating a vendor template against its
  declared profiles: resource/codec presence, type match, required safety
  resources, duplicate mappings.
- Dependencies: WP-06.
- Size: S.

## 3. Dependency graph

```text
WP-08 (ADR) ----------> WP-04 (media bypass)
WP-01 (scalars/safety) -> WP-05 (actions) --> photo mission
WP-01 ------------------> WP-06 (profiles/templates)
WP-02 (sensor codecs) --+
WP-11 (Lite3 recon) ----+--> WP-03 (6-DOF) ---+
                        +--> WP-07 (commander) +--> class 2/3 admission
WP-11 --> (only if DDS fails) WP-12
WP-06 --> WP-13 (conformance)
WP-09, WP-10: independent robot-local work
```

## 4. Waves

| Wave | Packages | Gate |
|---|---|---|
| Wave 1, start now, no hardware | WP-01, WP-08, WP-10 | none |
| Wave 2, wheeltec photo mission | WP-09, WP-04, WP-05 | WP-08 merged; map release available |
| Wave 3, Lite3 admission | WP-11, then WP-03, WP-02, WP-07, WP-06 | recon evidence; borrowed unit present |
| Wave 4, later classes | arm action reuse of WP-05, JointState via WP-02; humanoid stays planning-only | real hardware and mission |

## 5. Work package by robot class

| Package | Class 1 wheeled | Class 2 legged | Class 3 wheel-legged | Class 4 arm | Class 5 humanoid |
|---|---|---|---|---|---|
| WP-01 | primary | shared | shared | shared | shared (deferred) |
| WP-02 | optional (Range) | primary | primary | primary (JointState) | deferred |
| WP-03 | not used | primary | primary | not used | deferred |
| WP-04 | primary | shared | shared | optional | deferred |
| WP-05 | primary (nav) | primary (nav) | primary (nav) | primary (trajectories) | deferred |
| WP-06 | primary | primary | primary | primary | deferred |
| WP-07 | not used | required | required | not used | deferred |
| WP-08 | required | required | required | optional | deferred |
| WP-09 | required | not used | not used | not used | not used |
| WP-12 | not used | conditional | unlikely | not used | unlikely |

## 6. First buildable batch: WP-01 acceptance criteria

1. `cdr.go` decodes Int8, UInt8, Int16, UInt16 CDR payloads and encodes
   Bool and Int32 payloads; alignment and truncation errors are covered by
   table tests.
2. `properties.go` accepts the six new codec names and rejects unknown names
   with the existing error style; widened values surface as Int32.
3. The profile gains Charging, StatusWord, OperatingMode, and
   EmergencyStop resources without changing any existing resource.
4. The wheeltec example template maps the observed status topics and one
   emergency-stop write mapping.
5. `make test`, vet, and lint stay green with no network access.

### 6.1 WP-01 implementation status (2026-12-12)

Implemented under TDD; `make test`, vet, and lint stay green and network-free.

- `cdr.go` gained u8/i8/u16/i16 reader primitives with 1- and 2-byte CDR
  alignment and bounds checks, four widening decoders (all surface as
  Int32), plus `encodeCDRBool` and `encodeCDRInt32`.
- `properties.go` registers int8/uint8/int16/uint16 read codecs and
  bool/int32 write codecs; unknown names keep the existing validation
  error style. Write payload construction moved into the session-free
  `buildWritePayload` helper so the write contract is testable without a
  bridge.
- The profile adds Charging, StatusWord, OperatingMode, and
  EmergencyStop additively; no existing resource changed.
- The wheeltec template binds robot_charging_flag (Bool -> Charging),
  robot_red_flag (UInt8 -> StatusWord), and chassis_security
  (Int8 -> OperatingMode).
- Criterion 4 deviation: the EmergencyStop write mapping is not bound in
  the template because no emergency-stop ROS topic exists on the
  wheeltec chassis. The neutral profile resource and the bool write
  codec are delivered and tested; binding waits for the robot-side
  commander work (robot-side repository boundary), which owns the
  fail-safe and exposes the topic.

### 6.2 WP-01 live verification on the wheeltec (2026-12-12)

Read-only verification; the running device service container was not
touched and no motion topic was written. A throwaway harness drove the
production `zenoh.Connector` from the workstation through an SSH tunnel
to the bridge, subscribing to three unused probe topics. A robot-side
`ros2 topic pub` fed known values over the real bridge path; the harness
and all probe artifacts were removed afterwards.

- Decode results over two rounds, 45 frames per resource each:
  Bool true/false, UInt8 205/255 (widened to Int32), and Int8
  -56/-128 (sign-extended to Int32) all decoded exactly. The connector
  emitted the neutral value types declared in the profile.
- The three production status topics carry no traffic while the robot
  sits idle: the two charging flags are published only inside the
  auto-recharge flow, so silence at rest is expected, not a fault.
- Semantic correction from vendor source inspection: `chassis_security`
  is a control-direction topic. The wheeltec_robot node subscribes to it
  and translates non-zero values into a serial safety command
  (0xB0/0xB1) for the chassis MCU; its only DDS publisher is the Zenoh
  bridge. It remains bound as a read-only command echo in the template,
  explicitly must never appear under Writes, and stays silent until a
  commander drives a mode change.
- Residual bridge discovery entries for the deleted probe topics carry
  zero publishers and disappear with the DDS discovery lease; no robot
  node consumes them and no behavior is affected.

### 6.3 WP-05 implementation status (2026-12-13)

Implemented under TDD in five vertical slices; `make test`, vet, race, and
lint stay green and fully network-free behind a fake queryable seam.

Delivered:

- Neutral contract in `internal/robot/action.go`: GoalStatus vocabulary,
  GoalRequest, GoalHandle, GoalResult, and the standalone ActionConnector
  interface (SendGoal, GetGoalResult, CancelGoal). It is intentionally not
  merged into the base Connector interface so transports without actions
  do not carry unsupported methods; callers check the interface at the
  boundary. No action or vendor vocabulary appears outside mapping
  templates.
- Zenoh transport in `internal/robot/zenoh/`: a narrow `zenohSession`
  seam (`query.go`) wraps the concrete library session so request/reply
  runs against an in-process fake in tests; action CDR framing
  (`action_cdr.go`) covers SendGoal, GetResult, and CancelGoal with golden
  byte vectors, RFC 4122 v4 goal UUIDs, and the ROS action status code
  mapping; action mappings parse from a new `Actions` protocol property
  (`action_properties.go`); the connector methods and a connector-lifetime
  goal table live in `action.go`.
- Goal payloads use the `raw-cdr` goal codec: callers supply the
  action-specific goal body as hex CDR and the connector owns only the
  shared framing, keeping every action type (NavigateToPose,
  FollowJointTrajectory, future types) on the same mechanism. Schema-aware
  goal codecs are a later additive extension.
- The mock connector implements ActionConnector with an in-memory goal
  table so local development and driver tests have a hardware-free backend.
- The wheeltec device template carries a commented, ready-to-enable
  Actions block including the CycloneDDS RMW requirement.

Boundaries deliberately left open:

1. Northbound EdgeX wiring (HTTP write commands routed to ActionConnector,
   action resources in a device profile) is not built; it belongs to WP-06
   when the composable `robot-nav` capability profile is introduced. The
   connector contract and its tests are complete but have no production
   northbound caller yet.
2. Action feedback is consumed through the existing static Subscriptions
   mechanism on the feedback topic; per-goal dynamic subscribe/unsubscribe
   for the goal lifetime is deferred until the first live action server
   validates the topic lifecycle.
3. Cancel-to-estop and session-teardown cancellation are not wired; this
   inherits the WP-01 gap (no emergency-stop topic on the wheeltec) and
   waits for the robot-side commander.
4. Live verification against a real action server remains blocked on Nav2
   bring-up under rmw_cyclonedds_cpp and the WP-01 safety resource; the
   transport itself was already proven in the WP-05 spike.

### 6.4 WP-06 implementation status (2026-12-13)

Implemented under TDD; `make test`, vet, race, and lint stay green and
fully network-free.

Delivered:

- Capability fragments under `cmd/res/profiles/capabilities/`:
  `robot-base.yaml` (connectivity, power, state, safety: 8 resources) and
  `robot-nav.yaml` (pose, command, generic action resources: 7 resources).
  Fragment ownership is disjoint; a resource claimed twice fails
  composition. `compositions.yaml` declares the concrete profiles, because
  EdgeX binds one device to exactly one profile.
- `internal/provisioning`: fragment parsing, validation, merge, and the
  composition manifest. Value types are checked against the neutral
  robot value type surface and directions against R/W/RW.
- `cmd/profilegen` plus the `make profiles` target render deterministic
  profiles: `device.robot.base.yaml` (`nereid-robot-base`, base only) and
  the regenerated `device.robot.telemetry.yaml`
  (`nereid-robot-telemetry`, base plus nav, same profile name so existing
  devices and templates keep working). A golden test fails the suite when
  checked-in outputs drift from the fragments.
- Offline template conformance: every shipped device template is checked
  against the generated profiles and the real zenoh codec registry
  (injected as predicates, so provisioning stays transport-neutral). Rules
  cover profile existence, resource declaration, read/write direction
  matching, known read/write/goal codecs, required action keys, and
  duplicate mappings. The zenoh package exports `KnownReadCodec`,
  `KnownWriteCodec`, and `KnownGoalCodec` as the single source of truth.
- Northbound action wiring from WP-05 boundary 1 is closed in the driver:
  generic `Goal`, `GoalQuery`, and `GoalCancel` String writes are routed to
  a connector's optional `robot.ActionConnector`, with JSON envelopes and
  state returned through the cached `GoalStatus` String reading. Mock and
  zenoh connectors both support the path; connectors without actions
  return a clear error.
- The wheeltec template keeps its profile name and gains documentation for
  the action write envelope; no Lite3 template is added (recon-gated).

Deliberately not done:

1. `robot-camera`, `robot-legged`, and `robot-arm` fragments do not exist
   yet: no backing codecs or connectors are implemented, and the rule is
   that fragments only contain resources with a mechanism behind them.
2. The conformance checker validates shipped YAML offline; it is not wired
   into EdgeX dynamic device admission (`ValidateDevice` still validates
   protocol properties through the connector factory). Cross-checking
   dynamically provisioned devices against profiles is a later hardening
   step.
3. Per-goal dynamic feedback subscriptions remain deferred per section 6.3.

### 6.5 WP-02 implementation status (2026-12-13)

Structured sensor codecs implemented under TDD; all tests stay
network-free.

- `internal/robot/zenoh/sensor_cdr.go`: `decodeImu` (sensor_msgs/Imu,
  quaternion plus angular/linear vectors; three fixed 9-element
  covariance arrays bounds-checked and skipped), `decodeRange`
  (sensor_msgs/Range: radiation_type plus four float32 fields, with CDR
  4-byte alignment after the uint8), and `decodeJointState`
  (sensor_msgs/JointState: name/position/velocity/effort sequences).
- The reusable sequence primitive lives on `cdrReader`
  (`sequenceLength`, uint32 prefix, 4096-element allocation cap);
  element alignment reuses the existing stream-relative primitive
  readers. This is the first variable-length reader capability.
- All three reduce to JSON String documents, matching the Odometry
  pattern, so the neutral value type surface is unchanged. Registry
  names are `imu`, `range`, and `jointstate`; registration in
  `readCodecs()` makes them available to templates and the conformance
  gate without connector changes.
- Tests combine a hand-computed Range wire fixture (32 stream bytes,
  explicit padding offsets), builder-vs-hand equality, sequence
  alignment offset assertions (f64 elements at stream offsets 32, 48,
  64), empty sequences, truncation, bad encapsulation headers, and an
  over-long sequence rejection.
- The `robot-sensor` capability fragment (ImuJSON, JointStateJSON,
  RangeA..RangeF) now consumes the codecs, composed into the telemetry
  profile and bound in the wheeltec template; see section 6.8 for the
  live admission evidence. Lite3 IMU and later arm JointState reuse the
  same resources without new codecs.

### 6.6 WP-13 implementation status (2026-12-13)

- `cmd/conformance` is the offline onboarding gate CLI: it loads the
  generated profile index and every vendor template (including
  `.yaml.example`), runs the WP-06 `CheckDevice` rules against the real
  zenoh codec registries, reports one `OK <device> (profile <name>)`
  line per passing device, lists every violation in one run, and exits
  non-zero on any failure or an empty template directory.
- `make conformance` runs it against the shipped assets; current
  output: `OK wheeltec-bot1 (profile nereid-robot-telemetry)`, one
  device passed.
- Tests cover the shipped assets, a valid temp template, an unknown
  codec rejection that names both device and codec, and the empty
  directory failure. EdgeX dynamic device admission remains out of
  scope per section 6.4 item 2.

### 6.7 Architecture decision records (2026-12-13)

- `docs/architecture/adr/0001-three-layer-extension-model.md` records
  the accepted L0 config / L1 in-process Go connector / L2 sidecar
  model, the rejected plugin alternatives (eKuiper native and portable
  plugins, embedded runtimes, self-built IPC), the sidecar contract
  v0.1 (`<namespace>/<topic>` keys, CDR `00 01 00 00` payloads,
  liveliness token, OCI distribution), and the L2 end-to-end evidence
  from `examples/l2-sidecar/`.
- `docs/architecture/adr/0002-map-and-media-assets.md` closes WP-08:
  versioned `maps/<site>/<floor>/<map>/v<n>/` keys, PGM/YAML and PCD
  as first-class map formats, the asset reference event shape
  (storage_key, staging_url, size, sha256, content_type), credential
  ownership in NereidEdge, and RTSP as an acquisition mode. WP-04 is
  now unblocked.
- WP-12 remains untriggered: its gate is the WP-11 field evidence
  (DDS versus UDP on the physical Lite3), which has not been gathered.
  Starting the UDP connector before that evidence would violate the
  work package's own conditional rule.

### 6.8 Live wheeltec sensor admission (2026-12-14)

The merged image (WP-01/02/05/06/13) was admitted onto the physical
wheeltec unit (192.168.123.109, key-based SSH). All changes are
additive and read-only; no velocity or motion command was issued.

Phase 1, service upgrade:

- The robot pulls `ghcr.io/nereidai/nereidrobot:0.0.0-dev` directly, so
  the merge-triggered dev publication is the distribution path; the
  earlier docker tar load is no longer needed.
- `docker compose up -d device-robot` recreated only the device
  service. The bridge and EdgeX stack were untouched, the stored
  profile was kept by the SDK ("exists, using the existing one"), and
  the original two subscriptions resumed without a reading gap.

Phase 2, sensor telemetry (EdgeX 4.0.2 keeps the `/api/v3` prefix):

- The stored `nereid-robot-telemetry` profile accepted an additive
  `PUT /deviceprofile` (request body is an array) growing from 7 to
  17 resources; the device itself is updated through
  `PATCH /device` with a partial DTO keyed by name (`PUT` returns 405).
- Twelve subscriptions now run: the original odom and PowerVoltage
  rows plus imu/data_raw -> ImuJSON (imu, 200 ms interval),
  joint_states -> JointStateJSON (jointstate, 500 ms), six
  ultrasonic_data_A..F -> RangeA..RangeF (range, 1000 ms),
  robot_red_flag -> StatusWord (uint8), and robot_charging_flag ->
  Charging (bool). Writes are unchanged.
- Live evidence after restart: ImuJSON decodes full quaternion and
  both vectors (linear acceleration z about 9.84 m/s^2) at a measured
  4.4 Hz versus a 19.8 Hz raw topic; JointStateJSON decodes the four
  wheel joints with empty velocity/effort sequences at 1.8 Hz versus
  9.98 Hz raw; zero decode errors in the service log.
- Range, StatusWord, and Charging subscriptions are established but
  their topics are not currently publishing; data appears when the
  vendor nodes emit.
- Pre-change and post-change device/profile JSON snapshots and the
  admission scripts are stored on the robot under
  `~/nereidrobot/backup-20261214/`; rollback restores the snapshots
  and recreates the container.

The same resource names and bindings were back-ported into the
`robot-sensor` capability fragment, the telemetry composition, and the
shipped wheeltec template, which passes `make conformance`.
