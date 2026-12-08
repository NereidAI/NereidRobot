<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# ADR-003: Co-located container deployment topology

- Status: Accepted (revised after hardware validation)
- Date: 2026-12-08
- Deciders: NereidRobot maintainers
- Related: ADR-001 (transport-neutral connector abstraction), ADR-002
  (EdgeX device mapping)

## Context

The product robot runs a Docker engine and hosts, on one machine, native
ROS 2 nodes, a full EdgeX compose stack (including NereidEdge), and
NereidRobot itself. NereidRobot therefore needs two containerized pieces:
the device service and a `zenoh-bridge-ros2dds` sidecar.

Hardware validation on the reference robot established facts that the
initial all-host-network design did not account for:

1. DDS multicast discovery does not cross Docker network namespaces, so the
   bridge container must use host networking to see the native ROS 2 graph.
2. The EdgeX stack owns its own user-defined bridge network
   (`edgex_edgex-network`). Every EdgeX service and NereidEdge attaches to
   it and reaches keeper and the message bus by compose DNS names. A
   host-network container cannot resolve those names.
3. Keeper only binds the host loopback address, so host networking is not a
   viable way to reach it either.
4. A device service in keeper mode pushes its private configuration into
   keeper on first start and never overwrites stored keys later. A wrong
   first-start `Service.Host` therefore persists across redeployments.

Candidate layouts:

1. **Two host-network containers.** Simple for Zenoh, but the device service
   cannot resolve EdgeX DNS names or reach loopback-bound keeper. Rejected
   on the real stack.
2. **Mixed networking (accepted).** Host-network bridge; device service
   attached to the external EdgeX network; bridge additionally listens on
   the EdgeX network gateway.
3. **Native bridge process plus a containerized service.** Retained only for
   Docker-less robots via `dev/ros2/robot/install-bridge.sh`.
4. **Direct DDS from the Go container.** Rejected by ADR-001.

## Decision

- The bridge runs with `network_mode: host` so it joins the host DDS domain
  as an ordinary participant. Its Zenoh listener binds two host-internal
  endpoints: `127.0.0.1:7447` for native tooling and the EdgeX network
  gateway for the containerized service. Multicast scouting stays disabled.
  No address is tracked in git: the tracked `bridge.edgex.json5` carries a
  `__EDGEX_GATEWAY__` placeholder, rendered into the git-ignored
  `bridge.edgex.runtime.json5` by `render-bridge-config.sh`, which discovers
  the gateway with `docker network inspect`.
- The device service container attaches to the externally owned
  `edgex_edgex-network`; the compose project never creates that network.
  Keeper, core-metadata, and the message bus are reached through their
  compose DNS names, identical to every other EdgeX service.
- The service registers under the compose network alias `device-robot`
  (`SERVICE_HOST`), which is also its listen host because the common
  `ServerBindAddr` stays empty. `localhost` is forbidden: peer containers
  cannot call back a loopback-bound service.
- The non-secure reference stack sets
  `EDGEX_SECURITY_SECRET_STORE=false`; a secure deployment flips this and
  provisions the Vault token instead.
- Port 59993 is published on the host loopback only (`127.0.0.1:59993`),
  matching every other EdgeX service; host tooling and the UI work while
  LAN interfaces stay closed.
- The deployment ships two bridge configs: `bridge.json5` (loopback only,
  standalone host) and `bridge.edgex.json5` (placeholder template, rendered
  to the git-ignored runtime file when an EdgeX network exists). `.env`
  selects between them.
- The connector reaches the bridge by stable name, not a raw IP. A
  host-network container cannot join the EdgeX user-defined network, so
  Docker DNS cannot register the bridge there. Instead the device-service
  image entrypoint (`device-robot-entrypoint.sh`) discovers its own
  default-route gateway at start time and adds a `zenoh-bridge` entry to
  `/etc/hosts`. Docker's generic `host-gateway` keyword is not used because
  it points at the default Docker bridge gateway, not the EdgeX gateway. Device protocol properties therefore use
  `Endpoint: tcp/zenoh-bridge:7447`, and no tracked file contains a
  subnet-specific address; re-addressing only requires re-running the
  render script and recreating the containers.

## Consequences

- DDS never leaves the robot host, and Zenoh never binds a LAN-reachable
  socket: the EdgeX bridge gateway address is only routable inside that
  Docker network.
- The deployment depends only on the EdgeX compose network *name*; the
  gateway subnet is discovered at run time rather than configured, because
  Docker does not guarantee stable gateway addressing.
- Observed on the reference robot: after a host network outage the bridge
  process can stay alive while its DDS route manager stops rebuilding
  removed routes, so write commands return 200 but never reach ROS. The
  recovery is `docker compose restart zenoh-bridge`; routes rebuild within
  seconds. A future bridge health watchdog should automate this recovery.
- First-start configuration hygiene is an operational requirement. The
  deployment README documents the keeper remediation (updating the stored
  `Service/Host` row) for environments where an earlier run polluted it.
- A pre-existing device-service bug surfaced during this validation:
  `RobotDriver.Stop` dereferenced its logger when the SDK aborted bootstrap
  before `Initialize` completed. It now no-ops on an uninitialized driver
  and has a regression test.
- Docker-less robots keep the no-root native installer and workstation
  attach workflow; both share the same bridge release and connector code.
