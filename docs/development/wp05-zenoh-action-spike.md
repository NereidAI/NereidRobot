<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# WP-05 feasibility spike: ROS actions over Zenoh from the Go connector

Date: 2026-12-12. Status: live end-to-end verification completed on the
wheeltec robot. The path works, with two deployment constraints recorded
in section 5.

## 1. Question

Can the Go device service invoke ROS 2 services and actions through the
existing zenoh-plugin-ros2dds bridge using the already-vendored
tiny-zenoh-go library, without adding a ROS runtime to the service?

## 2. Client library: yes

The service vendors github.com/shabunin/tiny-zenoh-go v0.1.3. Inspection
of the module source and its examples confirms the full queryable API:

- `Session.Get(selector, ...GetOption)` returns a channel of `Reply`
  values; options include `WithPayload([]byte, Encoding)`,
  `WithTimeout`, and `WithTarget` (BEST_MATCHING, ALL, ALL_COMPLETE).
  Reference: examples/z_get/main.go.
- `Session.DeclareQueryable` exists for the server direction
  (examples/z_queryable), not needed by the connector but proving the
  query/reply path is complete in this library version.
- The existing connector already uses the same session type for
  pub/sub, so an action call reuses the configured transport,
  reconnect logic, and endpoint properties.

No library upgrade or new dependency is required.

## 3. Bridge mapping: measured on bridge 1.10.2

The robot runs `eclipse/zenoh-bridge-ros2dds:1.10.2-arm64` in host
network mode, namespace `/bot1`, listening on 127.0.0.1:7447 and the
EdgeX network gateway, scouting disabled. Findings below are measured
against this build, not inferred from generic docs.

- Service queryable keys have no `rq/`/`rr/` prefix. Bridge logs show
  `ROS:/add_two_ints <-> Zenoh:bot1/add_two_ints`. A native Zenoh
  client calls `Session.Get("bot1/<service>")` with a CDR payload.
  The `rq/...Request`/`rr/...Reply` DDS topic names exist only inside
  the bridge's DDS participant and are not Zenoh keys.
- Key expressions in tiny-zenoh-go reject leading and trailing slashes
  and empty chunks; use `bot1/add_two_ints`, never `/bot1/...`.
- Actions are first-class route kinds in this bridge
  (`route/action/srv`, `route/action/cli` in its source), built on the
  same queryable mechanism. A ROS 2 action remains three services plus
  two topics, so a Go action client is Get calls plus a feedback
  subscriber behind an action state machine.
- The admin space works over the same Get call. A query on
  `@/*/ros2/route/**` returned the complete inventory (topics,
  services, DDS endpoints, active nodes), including entries under
  `route/service/srv/bot1/...`. This is the discovery path for
  enumerating services and future action servers without hard-coding
  key expressions.
- The bridge rewrites DDS service framing itself: it inserts the
  16-byte Cyclone request header (client GUID, sequence) between the
  CDR encapsulation header and the body when forwarding to DDS, and
  strips it from the reply. A native client therefore sends plain
  CDR: 4-byte encapsulation header (`00 01 00 00` little-endian)
  followed immediately by the request body, where body alignment is
  relative to body start (an int64 sits at body offset 0 with no
  padding). Measured AddTwoInts request: 20 bytes; reply: 12 bytes
  (4 header + 8 int64). Values up to 10^10 and negative int64 values
  round-tripped exactly.
- Payload encoding is declared as `EncodingApplicationCDR` (well-known
  encoding id 7) in tiny-zenoh-go.

## 4. What the connector must implement

1. Goal UUID generation and CDR encoding of the action-specific
   SendGoal request; action names and message types stay in vendor
   mapping templates, never in the neutral contract (per scope rules).
2. A Get on the send_goal queryable with a bounded timeout, decoding
   the accepted flag and goal handle.
3. A feedback subscriber for the action's lifetime, throttled through
   the existing interval filter.
4. Result retrieval via get_result, surfacing the action result or
   error through a generic goal/result resource shape.
5. Cancellation via cancel_goal, wired to the emergency-stop and
   session-teardown paths.
6. Goal handle lifecycle that survives individual EdgeX requests:
   goal state must live in the connector, not in a request context.

The CDR work reuses the existing codec package; service request and
reply CDR framing is the same wire encoding as the topic codecs
already passing tests.

## 5. Live results and the two constraints

What was executed, all motion-free: a throwaway Go client built on the
vendored tiny-zenoh-go connected through an SSH tunnel to the bridge,
queried the admin space, then called a temporary
`demo_nodes_cpp/add_two_ints_server` on the robot with hand-built CDR
payloads, covering small values, a 10^10 result, and negative int64
values. Every call returned the exact result. The demo process and
all temporary files were removed afterwards.

Constraint 1, RMW homogeneity for services and actions. The bridge
embeds CycloneDDS. A service server running under the host default
FastDDS accepted native `ros2 service call` traffic but timed out when
called through the bridge (the bridge returned a Zenoh query error
"Timeout"). Restarting the same server with
`RMW_IMPLEMENTATION=rmw_cyclonedds_cpp` made the Zenoh path work
immediately, and a FastDDS CLI client then failed against that server
with a Cyclone history-size error. Topic pub/sub still works across
RMW implementations; only the service/action path is fragile. Any node
that offers a service or action the connector must call has to run on
rmw_cyclonedds_cpp, matching the bridge. This becomes a deployment rule
for Nav2 and for any robot-side commander.

Constraint 2, no external exposure of the bridge. It listens on
loopback and the EdgeX docker gateway only, by design. Workstation
access during development goes through an SSH tunnel; production
clients are containerized on the robot's EdgeX network. Do not open
7447 to the robot LAN.

Remaining unknowns, deferred to the navigation work rather than WP-05
transport work:

1. Query timeout and error mapping when no queryable matches, to be
   captured as contract-test fixtures while building the connector.
2. WiFi-drop behavior for an in-flight action goal: the goal should
   keep executing robot-side; reconnect re-attachment of feedback
   subscriptions still needs measurement.
3. Nav2 NavigateToPose end-to-end, which is blocked on AMCL/Nav2 being
   configured against the released v1 map and on the WP-01 emergency
   stop resource.

## 6. Nav2 verification checklist (when the navigation stack is ready)

1. Configure AMCL and Nav2 as on-demand units following the mapping
   target pattern; never run SLAM and Nav2 concurrently.
2. Force `RMW_IMPLEMENTATION=rmw_cyclonedds_cpp` for every Nav2 node
   and verify the action servers appear under
   `@/*/ros2/route/action/**` in the bridge admin space.
3. With the user holding the factory remote, drive send_goal,
   feedback, get_result, and cancel_goal from the Go client; verify
   goal UUID round-trip and timeout behavior.
4. Persist key expressions, CDR fixtures, and timings into the
   hardware-free contract tests behind a fake queryable.

## 7. Verdict

The spike's core question is answered positively and empirically: no
ROS runtime, new dependency, or bridge replacement is required for
WP-05. The existing Zenoh session and CDR codec package are sufficient;
the connector needs a queryable Get call plus an action state machine
and goal lifecycle. Sizing remains L, driven by the generic resource
shape and lifecycle rather than transport risk. WP-05 is unblocked
subject to its existing dependency on the WP-01 emergency-stop
resource and to the CycloneDDS RMW deployment rule.
