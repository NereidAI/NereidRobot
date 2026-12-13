<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Device service scope and terminology rules

## 1. Purpose statement

NereidRobot is an EdgeX Foundry southbound **device service**. Its single
purpose is to connect relatively generic robot systems (the ROS 1 and ROS 2
family today, other middleware later if a real unit requires it) to EdgeX
through transport-neutral, business-agnostic device resources.

It is not, and must not grow into, any of the following:

- a robot operating system or robot-side auxiliary system;
- a navigation, localization, mapping, planning, or exploration stack;
- a perception or sensor-fusion pipeline;
- a real-time motion or safety controller;
- a mission or fleet-management application.

Robot behavior is decided and executed on the robot. NereidRobot only
carries decoded data northbound and invokes generic robot interfaces
southbound.

## 2. In scope

Belongs in this repository when the concern is generic to any ROS-class
robot and independent of mission, vendor, and kinematics.

- Connector implementations of the `robot.Connector` contract
  (`internal/robot/...`), currently the Zenoh/ros2dds transport; new
  connector kinds only when no usable generic middleware surface exists.
- Codecs for standard middleware message types (for example CDR decoding
  of `std_msgs`, `sensor_msgs`, `nav_msgs`), as pure functions.
- The transport-neutral reading/command contract and composable capability
  profiles.
- Generic command channels: topic writes, and later generic service/action
  invocation. Action support is middleware capability, not a nav2 feature:
  `NavigateToPose` is merely the first expected action type, and action
  names stay in vendor mapping templates.
- Telemetry transport concerns: interval/delta filtering, connection state,
  caching, schema validation.
- Vendor mapping templates that confine topic names, frame names, message
  packages, and QoS choices to the provisioning layer.
- Binary asset handling by reference (metadata events plus object-storage
  references), never by tunneling large binaries through readings.
- Offline provisioning validation and onboarding conformance checks.

## 3. Out of scope

The following are robot-side or northbound responsibilities. They may be
studied as integration context, but no code or configuration that implements
them belongs in this repository, and they must not shape the neutral
contract beyond generic interface requirements.

- SLAM, map building, map editing, localization algorithm choice (AMCL,
  HDL, VIO/VSLAM, FAST-LIO, and similar).
- Global and local planning, route algorithms, exploration, obstacle
  avoidance, collision monitoring, costmap policy (nav2 controllers,
  FAR Planner, ROG-Map, and similar).
- Sensor fusion, IMU filtering or calibration, odometry production,
  TF bridge design.
- Real-time control loops, heartbeat commanders, gait and mode state
  machines, balance control, joint-level control.
- Object detection, visual servoing, marker homing, image processing.
- Keepout zones, footprint tuning, navigation parameter files, robot systemd
  units and launch files (these live in the local-only robot deployment
  tree, never in this service).
- Mission sequencing and business logic, for example
  navigate-photograph-return; that belongs to a northbound service.
- Cloud connectivity and cloud credentials; NereidEdge owns those.

Rule of thumb: if a component decides robot behavior, or interprets sensor
semantics beyond decoding a standard message into a neutral value, it does
not belong here.

## 4. What out-of-scope systems still require from this service

Robot-side choices are irrelevant to the service design except for the
generic interface pressure they create.

| Robot-side concern | Generic service capability it implies |
|---|---|
| Any action-based navigation or manipulation | generic ROS action invocation channel |
| High-rate IMU, joint, or state streams | structured codecs plus mandatory interval filtering |
| 3D pose from legged or hybrid robots | additive optional 6-DOF pose fields, planar contract unchanged |
| Mode, gait, emergency-stop interfaces | generic mode and safety resources, semantics supplied by mapping |
| Cameras, maps, point clouds | binary asset references, not binary readings |
| ROS 1-only robots | transport variant (bridge or future connector kind), no contract change |

The service must remain usable when none of those robot-side features exist,
and indifferent to which implementation the robot chooses.

## 5. Terminology rules

1. Resource names are generic, middleware-neutral, and business-neutral:
   `Connected`, `BatteryPercent`, `Pose`, `Velocity`, `State`, `Command`,
   and similar vocabulary.
2. No vendor, model, kinematic, or frame vocabulary in the base contract or
   profile resources: no `WheelOdom`, `base_footprint`, `Gait`, or topic
   names. Kinematic-specific terms are confined to composable capability
   profiles and never enter `robot-base`.
3. ROS type names, topic names, frame names, and message packages appear
   only in vendor mapping templates. EdgeX profile definitions stay free of
   middleware types.
4. Contract evolution is additive: new resources or optional fields may be
   added; existing field semantics never change.
5. One neutral term per concept across the codebase; mapping tables carry
   the translation to and from each robot's dialect.

## 6. Evaluation checklist for any new request

1. Does it produce or decide robot behavior? If yes, it belongs on the
   robot; reject it from this repository.
2. Is it specific to one vendor, kinematic form, or mission? If yes, it
   belongs in a mapping template or a northbound service, not the core.
3. Is it a transport, encoding, validation, or contract concern that any
   ROS-class robot could need? If yes, it is in scope.
4. Can it be named without business, vendor, or middleware vocabulary? If
   not, rework the abstraction or decline it.
5. Does it require changing an existing resource's meaning? If yes, it
   violates the additive rule and must be redesigned.

## 7. Relation to other documents

- `overview.md` defines the runtime architecture and layering.
- `reference-integrations.md` defines the one or two end-to-end reference
  robot cases that validate the generic contract without weakening this
  scope boundary.
- `../../robots/` holds robot-side implementations and robot platform
  research; those documents are integration context only and license no
  robot-behavior code in this repository.
- `../development/integration-workplan.md` classifies every work package as
  either a service deliverable or robot-side context.
