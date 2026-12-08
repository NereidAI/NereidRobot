<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Local ROS 2 development: amd64 workstation, arm64 robot

The workstation is `linux/amd64`; the reference robot is a native
`linux/aarch64` host running Ubuntu 22.04 + ROS 2 Humble, with no Docker and no
passwordless `sudo`. This document fixes the development topology so ROS 2
code, the Zenoh bridge, and this Go device service can be developed on the
workstation without cross-architecture surprises.

## Why the architectures cannot share build outputs

A colcon/CMake build is not portable: ELF binaries, generated type-support
libraries, and Python entry-point shebangs all embed the architecture and
interpreter path of the build host. A `build/` or `install/` tree copied from
amd64 to arm64 fails with `Exec format error` or, worse, silently mixes
message definitions from a different ROS 2 distribution. Cross-compiling ROS 2
is possible but expensive and does not represent the robot; it has no place in
the inner loop.

Three rules follow:

1. Every architecture builds its own artifacts, natively.
2. The container image tag matches the robot's ROS 2 distribution exactly.
3. DDS never crosses the host boundary; Zenoh is the only link between hosts.

## Topology

```text
linux/amd64 workstation
┌──────────────────────────────────────────────────────────────┐
│ docker compose (dev/ros2)                                    │
│   ┌────────────┐   DDS (compose network)   ┌─────────────┐   │
│   │ ros2       │◄─────────────────────────►│ bridge-local│   │
│   │ ros:humble │                           │ (router)    │   │
│   └────────────┘                           └──────┬──────┘   │
│                                                   │ tcp/7447 │
│                                                   │ 127.0.0.1│
│   ./cmd/device-robot (Go, native amd64) ──────────┘          │
└──────────────────────────────────────────────────────────────┘
                        │ tcp/7447 (--profile robot, optional)
                        ▼
linux/arm64 robot
┌──────────────────────────────────────────────────────────────┐
│ ROS 2 nodes (native, DDS on the robot only)                  │
│       │                                                      │
│ zenoh-bridge-ros2dds (router, namespace /bot1)               │
│       ▲                                                      │
│       └── tcp/0.0.0.0:7447  (Zenoh only, never DDS)          │
└──────────────────────────────────────────────────────────────┘
```

Three loops, each with a different job:

| Loop | Where it runs | What it is for |
|---|---|---|
| Simulation | amd64 container | Node logic, launch files, unit tests, `ros2 bag` replay |
| Attach | amd64 container + robot bridge | Real topics, `ros2` CLI, `rviz2` against the robot |
| Hardware | arm64 robot | Drivers, timing, e-stop, acceptance |

## The simulation loop (no robot required)

```bash
cd dev/ros2
sed "s/^LOCAL_UID=.*/LOCAL_UID=$(id -u)/; s/^LOCAL_GID=.*/LOCAL_GID=$(id -g)/" \
  .env.example > .env        # git-ignored; edit ROBOT_HOST later
docker compose --profile local up -d --build
docker compose exec ros2 bash
```

`.env.example` defaults to `ros:humble-ros-base` and `ROS_DISTRO=humble` to
match the reference robot; change both together if the robot runs another
distribution, because message definitions are not portable across them.

Inside the container:

```bash
source /opt/ros/$ROS_DISTRO/setup.bash
ros2 run demo_nodes_cpp talker
```

In a second shell on the workstation:

```bash
cd dev/ros2
docker compose exec ros2 bash -lc \
  'source /opt/ros/$ROS_DISTRO/setup.bash && ros2 topic echo /chatter'
```

The bridge publishes Zenoh on `127.0.0.1:7447` only. Once the Zenoh connector
(M1) exists, the Go service points at `tcp/127.0.0.1:7447` and the whole
pipeline runs without a robot:

```bash
make build
./cmd/device-robot            # Robot.Kind: zenoh, endpoint tcp/127.0.0.1:7447
```

Create and build packages inside the mounted workspace (`dev/ros2/ws/src`, or
any directory passed as `ROS2_WS`):

```bash
docker compose exec ros2 bash -lc '
  source /opt/ros/$ROS_DISTRO/setup.bash &&
  cd /ws/src &&
  ros2 pkg create --build-type ament_cmake my_robot_pkg --dependencies rclcpp std_msgs &&
  cd /ws && colcon build --symlink-install'
```

The workspace is a host bind mount, so editors see the source directly. The
container runs as your host UID (`LOCAL_UID`/`LOCAL_GID`, default 1000), so
`ros2 pkg create` and `colcon build` leave user-owned files in the checkout;
only `build/`, `install/`, and `log/` are git-ignored.

## The attach loop (real robot, amd64 tooling)

The reference robot is a native `aarch64` Ubuntu 22.04 + Humble host. It has no
Docker and its user has no passwordless `sudo`, so the bridge is installed into
`$HOME` from the upstream release archive instead of the Debian repository.
DDS stays on the robot; only Zenoh's `tcp/7447` crosses the LAN.

### One-time bridge install on the robot

The robot may not reach the public internet, so fetch the archive on the
workstation and copy it over:

```bash
cd dev/ros2/robot
V=1.10.2
A=zenoh-plugin-ros2dds-${V}-aarch64-unknown-linux-gnu-standalone.zip
curl -fLO https://download.eclipse.org/zenoh/zenoh-plugin-ros2dds/${V}/${A}
curl -fLO https://download.eclipse.org/zenoh/zenoh-plugin-ros2dds/${V}/sha256sums.txt

scp install-bridge.sh bridge.json5 "${A}" sha256sums.txt <robot-user>@<robot-ip>:~/
ssh <robot-user>@<robot-ip> "ZENOH_BRIDGE_ARCHIVE=\$HOME/${A} bash ~/install-bridge.sh"
```

`install-bridge.sh` verifies the checksum, unpacks into
`~/.local/zenoh-bridge/<version>/`, links `~/.local/bin/zenoh-bridge-ros2dds`
to it, and installs `bridge.json5` as `~/.config/zenoh/bridge.json5`. No root,
no Docker, no system packages; re-run it with a newer archive to upgrade.

Keep `libzenoh_plugin_ros2dds.so` next to the binary: the release ships it
separately, and the bridge loads it from its own executable directory. A
hand-copied binary alone aborts at startup with a missing plugin.

### Start the robot bridge

```bash
# Foreground; Ctrl-C stops it.
ssh <robot-user>@<robot-ip> \
  'ROS_DISTRO=humble ~/.local/bin/zenoh-bridge-ros2dds -c ~/.config/zenoh/bridge.json5'

# Or detached, for a longer session.
ssh <robot-user>@<robot-ip> \
  'ROS_DISTRO=humble setsid nohup ~/.local/bin/zenoh-bridge-ros2dds \
     -c ~/.config/zenoh/bridge.json5 > ~/zenoh-bridge.log 2>&1 < /dev/null &'

# Stop it again.
ssh <robot-user>@<robot-ip> 'pkill -f "zenoh-bridge-ros2dds[ ]-c"'
```

`ROS_DISTRO` is mandatory. The binary bundles message definitions for every
distribution and picks by that variable; without it, it assumes `iron`, which
breaks `ros_discovery_info` handling on Humble and Jazzy.

The log is the fastest health check: every entity should appear as
`Route Publisher (ROS:/odom -> Zenoh:bot1/odom) created`.

### Attach the robot graph to the container

```bash
cd dev/ros2                  # .env must carry ROBOT_HOST=<robot-ip>
docker compose --profile robot up -d
docker compose exec ros2 bash -lc \
  'source /opt/ros/$ROS_DISTRO/setup.bash && ros2 topic list | grep "^/bot1"'
```

```text
/bot1/imu/data_raw
/bot1/odom
/bot1/tf
...
```

Data flows the same way, no code on the robot:

```bash
docker compose exec ros2 bash -lc '
  source /opt/ros/$ROS_DISTRO/setup.bash && ros2 topic hz /bot1/imu/data_raw'
# average rate: 19.991
```

Only the robot's bridge declares a namespace (`/bot1`). The workstation bridge
deliberately does not strip it, so the two graphs never collide:

- robot `/odom` → `/bot1/odom` inside the container;
- the container's own `/odom` (simulation nodes) stays `/odom`;
- `rviz2` in the container can show both in one session.

The Go service talks to the robot's bridge directly at `tcp/<robot-ip>:7447`;
the `bridge-robot` compose service exists only so `ros2` CLI and `rviz2` inside
the container can see the robot, and it publishes no host port of its own.

## The hardware loop (arm64 robot)

Hardware packages are edited on the workstation but built natively on the
robot. Never copy `build/`/`install/` between hosts; sync source only:

```bash
export ROBOT_HOST=<robot-ip> ROS2_WS=~/ros2_ws ROS_DISTRO=humble

rsync -az --delete --exclude build --exclude install --exclude log \
  "$ROS2_WS/src/" "$ROBOT_HOST:$ROS2_WS/src/"

ssh "$ROBOT_HOST" "source /opt/ros/$ROS_DISTRO/setup.bash &&
  cd $ROS2_WS && colcon build --symlink-install"
```

For an extended hardware session, prefer VS Code Remote-SSH: the ROS 2
extension then resolves headers against the robot's arm64 installation, which
removes most of the remaining amd64/arm64 friction. Changes still land on the
robot via `rsync` or a git checkout; the robot is the only place where arm64
binaries are produced.

## DDS isolation

`zenoh-bridge-ros2dds` routes ROS 2 traffic over Zenoh; if two hosts also see
each other over DDS, every message arrives twice and can loop.

The workstation side is structural: the container's DDS lives on the `rosnet`
compose network, so its multicast never reaches the LAN, and the only published
socket is Zenoh (`127.0.0.1:7447`, simulation profile only).

On the robot nothing special is needed for this setup: the bridge is one more
participant in the robot's own domain and no other host joins it. Two caveats:

- The robot bridge listens on `tcp/0.0.0.0:7447` with no TLS and no
  authentication. Treat it as a development tool: start it for a session and
  stop it afterwards, and never expose it beyond the lab network.
- If the workstation ever runs ROS 2 natively (outside the container), its DDS
  multicast reaches the robot and the same data arrives twice. Give the native
  side a different `ROS_DOMAIN_ID`, or keep ROS 2 in the container.

Humble has no `ROS_AUTOMATIC_DISCOVERY_RANGE` (that arrived in Iron), which is
why neither bridge config relies on it.

## Deploying the Go service to arm64

The device service is pure Go and normally runs on the EdgeX node, not on the
robot. For a quick arm64 binary:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath \
  -o dist/device-robot-linux-arm64 ./cmd
```

The supported artifact remains the multi-arch image (`make image`, or the
release workflow). The local `nf-arm64-builder` buildx builder is a
QEMU/OCI builder: it is fine for checking that arm64 images build, but too
slow and too unlike real hardware for ROS 2 development.

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| `ros2 topic list` empty in the container | `ROS_DOMAIN_ID` differs between the `ros2` container and its local bridge |
| `--profile robot` shows only local topics | `ROBOT_HOST` wrong in `dev/ros2/.env`, robot bridge not running, or `tcp/7447` blocked; the robot bridge must listen on `0.0.0.0` |
| Robot topics appear as `/bot1/...` | Expected: the robot bridge exports under that namespace and the workstation bridge keeps the prefix |
| A `/bot1/...` topic is listed but `echo` stays empty | Check the source first: the publisher exists but sends nothing yet. Some wheeltec sensors (for example `ultrasonic_data_*`) are hardware-gated and silent until their subsystem is active. Run `ros2 topic hz <topic>` on the robot; the bridge only forwards what DDS actually carries |
| Robot uses FastDDS while the bridge image uses its own DDS stack | Harmless: both speak standard RTPS and interoperate with default QoS. A robot with extra NICs (for example a Horizon RDK `usb0`) needs no interface pinning as long as the bridge discovers the daemon on first start |
| Bridge aborts with a missing plugin | Only the binary was copied; `libzenoh_plugin_ros2dds.so` must sit beside it |
| Robot bridge log says `Assuming 'iron'` | `ROS_DISTRO` was not set when the bridge started |
| Messages rejected or type support errors | Container image and robot run different ROS 2 distributions |
| Duplicate or looping traffic | Both hosts share a DDS domain over the LAN |
| `Exec format error` after copying `install/` | Build artifacts moved between amd64 and arm64 |

## Not covered yet

- Gazebo simulation needs the desktop image and a GPU; the compose file is
  `ros-base` on purpose.
- The M1 acceptance suite will reuse `dev/ros2/` for a gated
  talker/listener + device-service smoke test; it must stay out of
  `make test`, which remains hardware- and network-free.
