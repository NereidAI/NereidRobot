<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Reference integration program

## 1. Why reference integrations exist

A transport-neutral contract is only credible after it has been proven
against real robot dialects. The reference integration program maintains
one or two complete, end-to-end validated pairings of real robot systems
with this device service. They serve three purposes:

1. Validate that the generic connector, codecs, profiles, and filtering
   actually cover live topic inventories and command surfaces.
2. Produce vendor mapping templates and onboarding runbooks that later
   robots of the same class can copy.
3. Give every contract change a concrete regression target: a new codec or
   resource must not break a validated reference.

Reference integrations are validation and onboarding assets, not product
features. They do not relax the scope boundary in `scope.md`: the service
core gains no vendor branches, and robot behavior stays on the robot.

## 2. Artifact ownership

A complete case spans three locations, each with different rules.

| Artifact | Location | Rule |
|---|---|---|
| Vendor mapping template | `cmd/res/devices/<vendor>-<model>.zenoh.yaml.example` | committed; endpoints and secrets stripped |
| Profile composition references | `cmd/res/profiles/` | generic resources only; no ROS vocabulary |
| Codecs and connector code | `internal/robot/...` | generic; reused unchanged by every case |
| Hardware-free tests | `*_test.go` next to the code | every codec used by a case is covered offline |
| Conformance report and runbook | `docs/development/reference-<vendor>-<model>.md` | committed; records evidence and procedures |
| Robot-side configs, launch files, systemd units | local-only robot deployment tree | never pushed; outside this repository |
| Live captures, maps, screenshots | local assets tree | never pushed |

The in-repository footprint of a new robot is therefore exactly one mapping
template plus one evidence document. Everything robot-specific that decides
behavior remains robot-side.

## 3. Completion criteria for a reference integration

A case counts as complete only when all of the following hold.

1. Transport: session connect, automatic reconnect, and the Connected
   resource transition are verified against the real bridge or fallback
   transport.
2. Inventory: the full live topic/type/rate/QoS list is captured; every
   topic is either mapped, explicitly deferred with a reason, or rejected as
   out of scope.
3. Read path: every declared resource is validated against live decoded
   data, including interval and delta filters at the real publication rate.
4. Write path: every writable resource is exercised at safe speed under
   human supervision; unmapped command surfaces are documented.
5. Profiles: the device declares a composable profile set (for example
   robot-base plus robot-nav); no resource outside the declared profiles is
   used.
6. Tests: every codec the case relies on has hardware-free unit tests;
   hardware validation is recorded as dated evidence, not as a test
   dependency.
7. Provisioning: the example template passes offline conformance checks
   with no endpoint or credential embedded.
8. Rollback: removing the device leaves the service with no residual state,
   and robot-side changes are fully reversible.

## 4. Selected reference cases

Two cases are planned. They are chosen to maximize coverage of the
generality claims, not to maximize robot count: two robots of the same
class would prove little.

### RI-1: wheeltec wheeled robot (class 1)

The baseline case, already partially integrated.

- Transport: native ROS 2 Humble DDS through the existing Zenoh bridge.
- What it proves: scalar and planar codecs, telemetry filters, twist and
  string writes, provisioning workflow, reconnect behavior, the
  robot-base/nav profile split.
- Expected first consumers of new work: WP-01 scalar expansion, WP-02 Range
  codec, WP-06 templates, later the generic action channel.
- Risk: low; hardware is on hand and the bridge is operational.

### RI-2: DeepRobotics Lite3 quadruped (class 2)

The generality stress case, started only after the recon session.

- Transport: ROS 2 cross-version interop to be verified, or the documented
  UDP connector kind if DDS interop fails.
- What it proves: 6-DOF additive pose fields, high-rate stream throttling,
  structured IMU/state codecs, generic mode and emergency-stop resources,
  and the rule that heartbeat command loops remain robot-side.
- Why it matters: different kinematics, different ROS generation, different
  control semantics, different state dimensionality. If the neutral
  contract survives RI-2 without breaking RI-1, the generality claim is
  evidenced rather than asserted.
- Risk: high; gated on transport evidence and borrowed-hardware safety
  constraints.

A wheel-legged hybrid, arm, or humanoid is not promoted to a reference case
until RI-1 and RI-2 are complete and a real unit plus mission exist.

## 5. Boundary with mission-level demonstrations

A mission such as navigate, photograph, and return may be demonstrated on
top of a reference robot, but the mission application is northbound work
and is not part of the reference integration deliverable. The case
validates the device-service surface end to end: readable resources,
writable commands, generic action invocation, and asset references. It does
not own task sequencing, map choice, or navigation tuning.

## 6. Relation to the work plan

Reference integrations are bundles of existing work packages, not new
scope.

- RI-1 draws on WP-01, WP-02 (Range subset), WP-04, WP-05, WP-06, WP-08,
  and WP-13.
- RI-2 draws on WP-02, WP-03, WP-05, WP-06, WP-11, and conditionally
  WP-12; robot-side packages WP-07 and WP-09 remain context and are never
  delivered from this repository.
- A reference case may only be declared complete against the criteria in
  section 3; partial progress is recorded in its evidence document.
