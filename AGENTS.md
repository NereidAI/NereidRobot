## Mandatory reading (in order)
1. NereidAI root treaty — follow it fully:
   local : ../NereidOverview/docs/treaty/AGENTS.treaty.nereidai-root.md
   online: https://raw.githubusercontent.com/NereidAI/NereidOverview/main/docs/treaty/AGENTS.treaty.nereidai-root.md
2. If AGENTS.tasks.pending.md exists in this repo, it contains outstanding
   one-time tasks; complete them, then delete each finished entry.

# NereidRobot AGENTS.md

This file stays slim: only the rules that must always be loaded. Architecture
detail lives in `docs/architecture/` and decisions in `docs/adr/`; read the
matching document on demand instead of duplicating it here.

## 1. Project scope

NereidRobot is an EdgeX Foundry **device service** (southbound) built with
`device-sdk-go/v4` v4.0.2. One EdgeX device maps to one ROS 2 robot: robot
telemetry becomes EdgeX async events, EdgeX write commands become robot
actuation. It is the southbound counterpart of NereidEdge, which is an
application service bridging EdgeX northbound to NereidLink. NereidRobot
never talks to NereidLink directly.

Coordinates: Go module `github.com/edgexfoundry/device-robot`; service key
and binary `device-robot`; GHCR image `ghcr.io/nereidai/nereidrobot`.

## 2. Iron rules

- **Connector boundary is inviolable (ADR-001).** `internal/driver` depends
  only on `internal/robot` abstractions (`Connector`, `Factory`, `Registry`,
  `Reading`, `Command`). Never import a transport-specific client (Zenoh,
  rosbridge, DDS, gRPC sidecar) from the driver. `internal/robot` must stay
  EdgeX-free: it defines its own `Logger` interface and neutral value-type
  constants; all EdgeX type mapping lives in the driver.
- **Transports are registered factories, selected per device.** A device's
  `Robot.Kind` protocol property selects the factory; absent `Kind` defaults
  to `mock`. New transports land as new packages that call
  `registry.Register(...)` from `Initialize`; no driver edit beyond the
  registration line. The mock connector is a permanent CI fixture, not
  throwaway code — keep it hardware- and network-free.
- **Async telemetry, cached reads (ADR-002).** Connectors stream readings via
  the injected `Emit` callback; the driver caches the latest value per
  resource and serves synchronous GET from the cache. A read must never block
  on the transport. `Discover` stays unimplemented; robots are explicitly
  provisioned.
- **SPDX headers + English-only are mandatory (root treaty §1/§2).** Every
  hand-written file starts with the `Copyright (C) 2026 NereidAI` +
  `SPDX-License-Identifier: Apache-2.0` header in the language's comment form
  (after the shebang; Markdown uses an HTML comment). Comments, docs, commit
  messages, logs, and user-facing strings are English-only. Exceptions:
  LICENSE, NOTICE, go.mod/go.sum.
- **No hardcoded proxies or mirrors (treaty §17).** Dockerfile, Makefile,
  scripts, and workflows keep `GOPROXY`/`ALPINE_MIRROR` and similar endpoints
  as empty defaults; regional networks inject them via environment or the
  git-ignored `local.mk`. No internal registry hostnames in tracked files
  (treaty §18).
- **Tag-sourced version model (treaty §19).** No VERSION file. The git tag
  keeps the leading `v`; artifacts use bare SemVer (`v0.0.1` → `0.0.1`), all
  other checkouts use `0.0.0-dev`. The Makefile builds only — never pushes;
  publication belongs to the workflows. No `latest` tag; the three-tag scheme
  is `VERSION`, `VERSION-<utc-timestamp>`, `VERSION-<short-sha>`.
- **Git discipline.** Commit only when explicitly asked. Use `git commit -s`
  (DCO trailer matching the author); no force-push, no hook-skipping without
  being asked. Never commit secrets; tracked config carries placeholders only.

## 3. Directory map

```text
cmd/main.go                  SDK bootstrap, service key device-robot
cmd/res/configuration.yaml   EdgeX config + Robot custom section
cmd/res/profiles/            Device profiles (nereid-robot-telemetry)
cmd/res/devices/             Provisioned devices (none shipped; README has templates)
internal/config/             Robot custom config, UpdateFromRaw hot-reload
internal/robot/              Transport-neutral boundary (no EdgeX imports)
internal/robot/mock/         In-process mock connector + its tests
internal/driver/             ProtocolDriver implementation and EdgeX mapping
docs/adr/                    MADR-style ADRs; new architectural decisions go here
docs/architecture/           Design documents
docs/development/            Local development workflows (ROS 2 across amd64/arm64)
dev/ros2/                    ROS 2 dev harness: amd64 compose stack + robot bridge installer
deploy/robot/                Co-located production deployment: host-network compose (ADR-003)
bin/                         CI helper scripts (OCI archive verification)
```

## 4. Verification commands

```bash
make test       # gofmt check + go vet + golangci-lint + full unit suite (CI gate)
make build      # static PIE binary at cmd/device-robot
make docker-dev # native local image (never pushes)
make image      # multi-arch OCI archive + bin/test-oci-image.sh verification
```

Run `make test` after every non-trivial change. The unit suite must stay
runnable with no ROS 2, broker, or hardware. If a change needs a live robot,
gate it behind a build tag or a separate suite; never make the default tests
require external processes.

## 5. Current state and next work

Planning skeleton: mock transport only; no Zenoh/ROS 2 connector yet. The
ordered milestones are in [MILESTONES.md](MILESTONES.md). Before implementing
a transport, read ADR-001 and the NereidFleet bridge-first material
(`zenoh-plugin-ros2dds`, CycloneDDS isolation); do not reintroduce an
`rmw_zenoh` RMW-replacement path. When hardware or a ROS 2 simulator is
available, add end-to-end acceptance as a separate suite rather than relaxing
the mock-based unit tests.
