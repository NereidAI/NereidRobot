<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Arm Device Connect evaluation

Date: 2026-12-11.

Source: <https://github.com/arm/device-connect> (Apache-2.0, Python monorepo)
and the README of each package. This is an external technology evaluation;
no code dependency is introduced by this document.

## 1. What it is

Device Connect is an Arm-published protocol and SDK set for connecting
devices, robots, and AI agents. Three packages plus an integration test
suite:

| Package | Role | Key surface |
|---|---|---|
| device-connect-edge | Python runtime on the device | `DeviceDriver` with `@rpc`, `@emit`, `@periodic`, `@on` decorators; `DeviceRuntime` handles registration, heartbeat, routing |
| device-connect-server | optional server | device registry (etcd), commissioning with PIN, ACLs, multi-tenant isolation, audit log, `devctl`/`statectl` CLIs |
| device-connect-agent-tools | AI agent SDK | four hierarchical meta-tools (`describe_fleet`, `list_devices`, `get_device_functions`, `invoke_device`) with Strands, LangChain, Claude SDK, and MCP adapters |

Transport facts:

- Backends: Zenoh (default, core dependency), NATS, MQTT behind one
  messaging abstraction.
- Two topologies: zero-infrastructure D2D using Zenoh multicast scouting
  (LAN only, documented limit roughly 50-100 devices, in-memory peer
  table), and infrastructure mode with router plus registry (thousands of
  devices).
- Subjects follow `device-connect.{tenant}.{device_id}.{presence|event|...}`.
- Security: Zenoh mTLS or NATS JWT/NKey, per-device credentials, tenant
  namespaces. The README states security is still actively expanding.
- RPC is JSON-RPC style request/response over the mesh; events are
  pub/sub. There is no ROS, DDS, CDR, QoS, or TF concept anywhere in the
  project.

## 2. Maturity

- The official site labels the project "open source, preview". Small,
  young repository: around three dozen commits, just over one hundred
  stars, open issues and pull requests in single digits/teens.
- Python only, published to PyPI, unit tests run without external
  services, Docker-based integration tests exist.
- Security and server features are explicitly work in progress.
- Open issues show real field problems rather than neglect: D2D discovery
  fails on multi-homed or multicast-hostile networks (#51), a broadcast
  race loses early replies (#66), selector/CEL hardening gaps (#50), and
  a Rust implementation has been requested (#58).
- Assessment: suitable for controlled prototyping, not as a production
  dependency or a registry of record yet. Pin exact versions if used. The
  D2D mode is additionally suspect in the office WiFi environment, which
  is cross-subnet and multicast-constrained.

### 2.1 Layer correction

An earlier draft framed this as a device-management platform for teams
without one. That framing is wrong. The project occupies the agent-to-
device protocol layer (MCP-compatible discover, invoke, status, subscribe
primitives), which is distinct from the EdgeX device-management and
telemetry layer. EdgeX has no native agent-facing contract, so the
protocol pattern is not redundant with EdgeX even though the optional
etc-based registry is. The strategic value is the protocol and tool
shape, not the server runtime.

## 3. Comparison with NereidRobot

| Dimension | NereidRobot (this repo) | Device Connect |
|---|---|---|
| Language/runtime | Go EdgeX device service | Python SDKs and server |
| Center of gravity | EdgeX southbound, ROS robot onboarding | AI-agent-native device mesh |
| Robot semantics | ROS 2/1 via ros2dds bridge, CDR codecs, QoS, topic mapping | none; driver author wraps hardware manually |
| Transport | Zenoh client to a co-located router | Zenoh/NATS/MQTT, router or D2D scouting |
| Device model | EdgeX profiles, resources, neutral value types | driver methods decorated as RPC/events, registry entries |
| Registry/lifecycle | EdgeX core-metadata as system of record | optional etcd registry plus commissioning flow |
| Agent exposure | none today; NereidEdge owns northbound | built-in MCP and LLM framework adapters |
| Security | EdgeX provisioning model; no device-auth layer of its own | mTLS/JWT, PIN commissioning, ACLs, tenants (maturing) |

The only technical common ground is Zenoh itself, including the same
listener convention (tcp host:7447). One Zenoh router can carry both
ros2dds bridge keys and Device Connect subjects without protocol coupling.

## 4. Overlap and gap

Device Connect replaces none of our existing code. The hard parts of this
project are ROS-specific and absent there:

- CDR codecs and the neutral type contract;
- ros2dds bridge operation, QoS handling, scan filtering deployment;
- EdgeX driver lifecycle, hot reload, conformance validation;
- vendor mapping templates and the capability profile discipline.

What it offers that we do not have:

1. an agent-facing invocation path with an MCP bridge;
2. hierarchical fleet discovery that bounds LLM context to four
   meta-tools instead of one tool per device function;
3. a device commissioning and credential model (PIN, mTLS/JWT, tenants);
4. a D2D mode with no broker or registry, useful for bench demos;
5. a decorator-based driver pattern that is readable for robot-side
   Python code.

## 5. Integration options

### Option A: robot-side DeviceDriver spike (robot-side, allowed)

Build a `device-connect-edge` driver in `robots/<product>/` using rclpy:
subscribe to the same ROS topics the EdgeX mapping uses, expose generic
resources with our vocabulary (pose, battery, state, command, emergency
stop) as `@rpc`/`@emit`, run in D2D mode with no server. An MCP client can
then discover and invoke the robot on the LAN.

- Merit: exercises the agent path without touching the Go service or
  EdgeX; stays inside the robots/ boundary from `../architecture/scope.md`.
- Cost: a second mapping of robot data to maintain; Python process added
  to the robot; immature dependency.
- Fit: experiment only, behind an explicit spike directory.

### Option B: EdgeX to agent adapter in NereidEdge (northbound, preferred long term)

Keep EdgeX as the sole southbound system of record. NereidEdge exposes
EdgeX devices through the Device Connect agent contract (or a compatible
MCP bridge), reusing the four meta-tools pattern. The robot runs nothing
new; no second registry exists.

- Merit: one device lifecycle, one mapping layer, agent access added where
  northbound policy and credentials belong.
- Cost: work lands in the NereidEdge repository, not this one.
- Fit: consistent with the documented scope boundary.

### Option C: local commander runtime for heartbeat robots

For Lite3-class robots, a `device-connect-edge` driver could host the
robot-side commander (mode handshake, heartbeat loop, emergency stop),
speaking ROS southbound and the mesh northbound. This is a packaging
choice for robot-side code that already has to exist; Device Connect is
not required to build it, and adopting it before Option A proves value
would be premature.

### Option D: borrow ideas only

Adopt no dependency, but reuse three designs: the hierarchical
four-tool discovery for any future agent API, the commissioning/credential
shape for our eventual onboarding security story, and the decorator
driver pattern as style guidance for robot-side Python.

Rejected implicitly: running the Device Connect registry alongside EdgeX
(dual systems of record), replacing the EdgeX path with this project (no
ROS support), or importing any Python into the Go service.

## 6. Recommendation

1. Add no dependency to the Go service now; this report is the only
   deliverable at this stage.
2. If agent access is wanted this quarter, run Option A as a time-boxed
   robot-side spike on the wheeltec robot, D2D mode, read-only plus one
   safe command, with generic resource names only. Exit criteria: MCP
   discovery and one invoke work on the LAN; then decide whether the
   second mapping is worth maintaining.
3. Treat Option B as the strategic direction; the agent contract belongs
   in NereidEdge on top of EdgeX, not on the robot and not in this repo.
4. Track upstream maturity (security GA, release cadence, real robot
   adopters) before any production use.

## 7. Impact on the work plan

- WP-01 through WP-06 and WP-13 are unchanged; Device Connect does not
  affect the EdgeX connector, codecs, or profiles.
- WP-05 (generic ROS action invocation) remains an independent
  requirement; the JSON-RPC style of Device Connect is a contract
  reference for goal/result/error shapes but does not implement ROS
  actions.
- A possible new robot-side spike package would live under
  `robots/wheeltec/` and is not promoted to a work package until the spike
  demonstrates value.
- No change to `scope.md`: agent mesh adapters and registries stay outside
  this service.

## 8. Adoption mapping inside NereidEdge

The NereidEdge repository already contains the machinery this integration
needs, so no new distribution mechanism is required.

Agent/MCP side (NereidEdge is Go; the upstream project is Python):

- Reimplement the four meta-tools against EdgeX APIs: core-metadata device
  inventory for fleet listing, device resources and commands for function
  schemas, core-command for invocation. The MCP bridge keeps the constant
  four-tool surface regardless of fleet size.
- Feed event-driven agents from the existing NereidEdge MQTT/event
  pipeline using the upstream wildcard-subscription pattern as reference.
- The upstream Python packages are design references, not dependencies.

Configuration and credential delivery:

- Non-secret runtime configuration (`ZENOH_CONNECT`, `MESSAGING_BACKEND`,
  broker URLs, `TENANT`) maps to a new connector `Handler`
  (Type/Apply/Delete) under NereidEdge `internal/connector`, delivered by
  the existing idempotent applier.
- Secrets (NATS JWT/NKey, mTLS key material, commissioning PIN) map to new
  typed entries in the `internal/secrets` catalog plus a `Binder`
  implementation, following the existing onvif binder pattern. The binder
  renders the upstream `.creds.json` bundle onto the robot; connector
  specs reference values with the existing `secret://` scheme, and
  re-hello re-delivery gives credential rotation for free.
- EdgeX protocol properties are not a secret store: credentials must never
  appear in plaintext provisioning YAML.
- The upstream commissioning flow assumes a device-side HTTP endpoint and
  a factory PIN/NKey; NereidEdge implements the server half and a robot
  receiver is still required. mTLS CA issuance, short-lived certificate
  rotation, and revocation are new work, not provided upstream. The
  insecure D2D mode is lab-only.

## 9. Open questions

1. Is MCP/agent access a committed requirement, or exploratory?
2. If required, should NereidEdge consume Device Connect as a library or
   reimplement the four meta-tools against EdgeX APIs?
3. Does any current customer mandate NATS or MQTT, or is Zenoh sufficient
   for the planned fleet?
4. What is the device commissioning security target (mTLS, PIN flow) once
   fleets grow beyond lab provisioning?
