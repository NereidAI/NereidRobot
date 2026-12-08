<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Contributing to NereidRobot

Thanks for taking the time to contribute. NereidRobot is an EdgeX Foundry
device service that connects ROS 2 robots to EdgeX through a transport-neutral
robot connector abstraction. This guide covers the local toolchain, the commit
rules, and the repository-specific conventions.

## Development setup

- Go 1.27.3, matching the `go.mod` directive and the Dockerfile base image.
- golangci-lint v2.15.0 is required by `make lint` and `make test`.
- No ROS 2 installation is required for the default build or test suite: the
  skeleton ships an in-process mock connector, and real robot transports are
  pluggable implementations behind the `internal/robot` connector interface.

## Build and test commands

Only commands that exist in the repository are listed below.

```bash
# Aggregate local gate: gofmt check, go vet, golangci-lint, and the full test
# suite. Run this before every submission.
make test

# Individual gates.
make unittest      # Go unit tests via the project's test flags
make vet           # go vet
make lint          # golangci-lint
go test ./...      # Run the full test suite directly with the go tool

# Container images, built locally only. Make never performs a docker login
# or a push; GHCR publication is owned exclusively by the GitHub Actions
# release workflows.
make docker-dev    # Native local image tagged with the full GHCR coordinates
make image         # Multi-architecture OCI archive under dist/, not loaded
```

## Developer Certificate of Origin

Every contribution must be signed under the Developer Certificate of Origin.
Create commits with `git commit -s`, which adds a `Signed-off-by` trailer
using your configured git identity:

```bash
git -c user.name='Your Name' -c user.email='you@example.com' commit -s
```

The `Signed-off-by` trailer must match the commit author exactly. The
repository's DCO GitHub Actions workflow (`.github/workflows/dco.yml`) checks
every non-merge commit in a pull request and fails the build when a matching
trailer is missing.

## SPDX license headers

Every hand-written source file starts with an SPDX header using the comment
form of its language:

- Go, shell, YAML, workflows, the Makefile, and dotfiles use the `//` or `#`
  comment form with `Copyright (C) 2026 NereidAI` and
  `SPDX-License-Identifier: Apache-2.0`.
- Markdown files use an HTML comment on the first line:
  `<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->`.
- Shell scripts place the header immediately after the shebang line.

Exceptions that intentionally carry no header: the `LICENSE` and `NOTICE`
legal texts, JSON files, `go.mod`/`go.sum` and other generated lock files.

## Language rules

- All code comments, committed documentation, commit messages, API response
  messages, and log messages are written in English.
- User-facing robot data (ROS 2 message fields, device profile resource
  names) keeps its upstream identifiers; do not translate protocol data.

## Robot connector boundary

- The transport-neutral interfaces in `internal/robot` are the only boundary
  the driver depends on. Never import a transport-specific client (Zenoh,
  rosbridge, DDS, gRPC sidecar) from `internal/driver`.
- New transports register a factory through the connector registry and are
  selected per device by the `Robot.Kind` protocol property. The mock
  connector is the only transport that must work without external processes
  or hardware and stays the basis of unit tests and CI.

## Pull request checklist

- [ ] `make test` passes locally.
- [ ] Every commit carries a matching `Signed-off-by` trailer.
- [ ] New source files carry the SPDX header in the correct comment form.
- [ ] Comments, docs, and user-facing strings are English-only.
- [ ] No secrets, credentials, internal hostnames, or private network
      addresses are committed; configuration files contain placeholders only.
- [ ] No transport-specific dependency leaks across the `internal/robot`
      boundary.
