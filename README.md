<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# NereidRobot

[![CI](https://github.com/NereidAI/NereidRobot/actions/workflows/ci.yml/badge.svg)](https://github.com/NereidAI/NereidRobot/actions/workflows/ci.yml)
[![DCO](https://github.com/NereidAI/NereidRobot/actions/workflows/dco.yml/badge.svg)](https://github.com/NereidAI/NereidRobot/actions/workflows/dco.yml)
[![License](https://img.shields.io/github/license/NereidAI/NereidRobot)](LICENSE)
[![Architectures](https://img.shields.io/badge/arch-amd64%20%7C%20arm64-627185?logo=linux&logoColor=white)](https://github.com/NereidAI/NereidRobot/actions/workflows/release.yml)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](go.mod)
[![Conventional Commits](https://img.shields.io/badge/Conventional%20Commits-1.0.0-fe519e?logo=conventionalcommits&logoColor=white)](https://www.conventionalcommits.org/)
[![GHCR image](https://img.shields.io/badge/GHCR-image-2496ED?logo=docker&logoColor=white)](https://github.com/NereidAI/NereidRobot/pkgs/container/nereidrobot)

NereidRobot is an EdgeX Foundry **device service**, built with Device SDK Go
v4.0.2, that connects ROS 2 robots to EdgeX. One EdgeX device represents one
robot; the service maps robot telemetry onto EdgeX async events and maps
EdgeX write commands onto robot actuation.

The service does not bind itself to one ROS 2 transport. A transport-neutral
connector abstraction (`internal/robot`) isolates the EdgeX driver from the
wire protocol. The planning skeleton ships an in-process **mock** connector
that needs no hardware; the planned primary production transport is the
Zenoh/ROS 2 bridge (`zenoh-plugin-ros2dds` on the robot, pure-Go Zenoh client
in this service), consistent with the NereidFleet bridge-first topology.

## Implementation status

Planning phase. The repository currently contains:

- the full EdgeX `ProtocolDriver` lifecycle (validate, admit, start, stop,
  add/update/remove, cached reads, write commands, async telemetry);
- the connector factory/registry boundary and a deterministic mock transport
  covered by unit tests that run without ROS 2, brokers, or hardware;
- the `Robot` custom configuration section with Keeper hot-reload;
- a generic telemetry device profile and provisioning documentation;
- the container build, OCI multi-architecture packaging, and the complete CI
  pipeline (test gate, image packaging, DCO, dev/release publication).

No real robot transport is implemented yet. The Zenoh connector is the next
milestone (see [MILESTONES.md](MILESTONES.md)); end-to-end acceptance waits
for robot hardware or a simulated ROS 2 environment.

## Architecture

```text
ROS 2 robot(s)
   │  DDS topics / services / actions
   ▼
robot-side bridge (planned: zenoh-plugin-ros2dds)
   │  transport wire protocol
   ▼
NereidRobot (this repository)
   ├── internal/robot      transport-neutral Connector / Factory / Registry
   ├── internal/robot/mock hardware-free connector for tests and development
   └── internal/driver     EdgeX ProtocolDriver, async events, type mapping
   ▼
EdgeX core-metadata / core-command / message bus
   ▼
NereidEdge (application service) → NereidLink
```

The dependency direction is one-way: `cmd` → `internal/driver` →
`internal/robot`. Transport packages implement the `robot.Connector`
interface and register a factory; the driver never imports a
transport-specific client, and `internal/robot` never imports EdgeX modules.
See [ADR-001](docs/adr/ADR-001-robot-transport-abstraction.md) and
[ADR-002](docs/adr/ADR-002-edgex-device-mapping.md).

## Quick start

### Prerequisites

- Go 1.27.3 (the toolchain downloads automatically when `GOTOOLCHAIN=auto`).
- golangci-lint v2.15.0 for `make lint` / `make test`.
- No ROS 2 installation is required: the mock connector is self-contained.

### Build and verify

```bash
make build       # Build cmd/device-robot for the current platform
make test        # gofmt check, go vet, golangci-lint, full unit test suite
```

### Configure

Edit `cmd/res/configuration.yaml`. The service-specific section is minimal
and transport-neutral; per-robot connection parameters live on each device's
`Robot` protocol properties instead:

```yaml
Robot:
  Limits:
    MaxDevices: 64   # 0 disables the limit
```

Provision a hardware-free mock robot by dropping a device file under
`cmd/res/devices/` (see that directory's README for the full template):

```yaml
deviceList:
  - name: example-robot-mock
    profileName: nereid-robot-telemetry
    protocols:
      Robot:
        Kind: mock        # absent Kind defaults to mock
        PeriodMs: "1000"
```

### Run

```bash
make build
./cmd/device-robot
```

Run the binary from the repository root so it finds `cmd/res`, or pass the
standard EdgeX configuration-provider options. The service key is
`device-robot` and its provisional HTTP port is `59993`.

## Docker and Compose

```bash
# Native local image tagged with the full GHCR coordinates (three-tag scheme).
make docker-dev

# linux/amd64,linux/arm64 OCI archive under dist/; not loaded or pushed.
make image
```

Make never performs a `docker login` or push. Regional build networks inject
`GOPROXY` / `ALPINE_MIRROR` through the environment or the git-ignored
`local.mk` (copy `local.mk.example`); tracked files keep empty pristine
defaults.

## Versioning, CI, and publication

There is no `VERSION` file. An exact `v*` git tag is the release source
(`v0.0.1` → `0.0.1`); every other checkout uses `0.0.0-dev`.

| Flow | Trigger | Output | GHCR push |
|---|---|---|---|
| Source gate | PR / push to main | golangci-lint, `make test` | No |
| Image packaging | PR / push to main | Multi-arch OCI archive artifact (14-day retention) | No |
| Dev publication | Push to main only | `0.0.0-dev` and `0.0.0-dev-<sha>` via the org reusable workflow | Yes |
| Release publication | SemVer `v*` tag | Bare-version three-tag scheme, amd64+arm64 | Yes |

The DCO workflow requires a `Signed-off-by` trailer on every non-merge
commit (`git commit -s`). No workflow creates a `latest` tag, and pull
requests can never publish.

## Documentation

- [Milestones](MILESTONES.md)
- [Architecture overview](docs/architecture/overview.md)
- [Local ROS 2 development (amd64 workstation + arm64 robot)](docs/development/local-ros2.md)
- [Co-located robot deployment](deploy/robot/README.md)
- [ADR-001: transport-neutral connector abstraction](docs/adr/ADR-001-robot-transport-abstraction.md)
- [ADR-002: EdgeX device mapping and telemetry model](docs/adr/ADR-002-edgex-device-mapping.md)
- [ADR-003: co-located host-network container deployment](docs/adr/ADR-003-co-located-container-deployment.md)
- [Contributing](CONTRIBUTING.md)
- [Security reporting](SECURITY.md)
- [Code of conduct](CODE_OF_CONDUCT.md)

## License

NereidRobot is licensed under the Apache License, Version 2.0. See
[LICENSE](LICENSE) and [NOTICE](NOTICE) for the license and attribution
notices.

## Acknowledgments

NereidRobot builds on [EdgeX Foundry](https://www.edgexfoundry.io/), the
vendor-neutral open-source edge IoT framework hosted by the Linux Foundation.
It is implemented as an EdgeX device service on top of `device-sdk-go` and
the `go-mod-*` support libraries. EdgeX source code is available at
[github.com/edgexfoundry](https://github.com/edgexfoundry).
