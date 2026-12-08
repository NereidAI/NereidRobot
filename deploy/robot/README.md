<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Co-located robot deployment

Production deployment for a robot that runs Docker alongside its native ROS 2
nodes and an EdgeX compose stack (the reference host also runs NereidEdge).
The two containers use deliberately different network modes, validated on
the wheeltec arm64 reference robot. See
[ADR-003](../../docs/adr/ADR-003-co-located-container-deployment.md).

```text
robot host (linux/arm64, native ROS 2 Humble)
│
│  host network namespace
│  ┌──────────────────────────────────────────────┐
│  │ native ROS 2 nodes (DDS, host domain 0)       │
│  │ container zenoh-bridge (network_mode: host)  │
│  │   listens 127.0.0.1:7447  (native tooling)    │
│  │   listens <edgex-gateway>:7447 (rendered)     │
│  └───────────────┬──────────────────────────────┘
│                  │ Zenoh, host-internal addresses only
│  edgex_edgex-network (external, owned by the EdgeX stack)
│  ┌───────────────▼──────────────────────────────┐
│  │ container device-robot                        │
│  │   entrypoint maps zenoh-bridge → its default  │
│  │   route gateway discovered at start time      │
│  │   keeper/mqtt-broker reached by compose DNS   │
│  │ edgex-core-keeper, edgex-mqtt-broker, ...     │
│  └───────────────────────────────────────────────┘
```

No IP address is tracked anywhere. Two runtime discovery steps replace it:

1. `render-bridge-config.sh` inspects the EdgeX Docker network, finds its
   gateway (the host on that network), and renders the git-ignored
   `bridge.edgex.runtime.json5` from the placeholder template
   `bridge.edgex.json5`. The host-network bridge then binds that gateway.
2. The device-robot image entrypoint discovers its own default-route gateway
   and adds a `zenoh-bridge` entry to `/etc/hosts`, so a device Endpoint is
   always `tcp/zenoh-bridge:7447`. Re-addressing or recreating the EdgeX
   network needs no document or image change — re-run the render script and
   recreate the containers.

DDS never leaves the host, and Zenoh binds only host-internal addresses
(loopback and the EdgeX bridge gateway); neither is reachable from the
robot's LAN interfaces.

Robots without a Docker engine use the no-root native installer instead; see
[the development guide](../../docs/development/local-ros2.md) and
[`dev/ros2/robot/install-bridge.sh`](../../dev/ros2/robot/install-bridge.sh).

## Prerequisites

- Docker Engine with the Compose v2 plugin, and socket access without a
  password: `sudo usermod -aG docker <user>`, then log in again.
- An EdgeX compose stack already running on the host. Note its network name
  (`docker network ls`, conventionally `edgex_edgex-network`). Its gateway
  address is discovered automatically; no address needs to be noted or
  configured.
- Native ROS 2 nodes already running, and their `ROS_DOMAIN_ID` known
  (unset means domain `0` on Humble).
- Both images available locally, or loaded from archives in air-gapped
  sites (see below).

## Configure

```bash
cd deploy/robot
cp .env.example .env
```

Edit `.env`:

- `DEVICE_ROBOT_IMAGE` / `BRIDGE_IMAGE` — image tags to run.
- `EDGEX_NETWORK` — the external EdgeX compose network this project attaches
  to; it is never created here.
- `BRIDGE_CONFIG_FILE` — `bridge.edgex.runtime.json5` (rendered from the
  placeholder template, two host-internal listeners; the default when an
  EdgeX network exists) or `bridge.json5` (loopback only, standalone host).
- `SERVICE_HOST` — the compose network alias `device-robot`. It becomes both
  the registered base address and the listen host; it must never be
  `localhost`, because core-command calls this service back over the EdgeX
  network.
- `EDGEX_SECURITY_SECRET_STORE` — `false` for the non-secure reference stack
  (no Vault).
- `ROS_DOMAIN_ID` / `ROS_DISTRO` — must match the host ROS 2 nodes.

## Run

When an EdgeX network is present, render the bridge configuration first so
its listener binds the discovered network gateway:

```bash
./render-bridge-config.sh
# -> writes bridge.edgex.runtime.json5 (git-ignored), re-run after any
#    EdgeX network re-creation or re-addressing
```

Then start the stack:

```bash
docker compose up -d
docker compose ps
docker compose logs -f zenoh-bridge
```

The device-robot startup log confirms the name mapping, for example
`device-robot-entrypoint: mapped zenoh-bridge -> <gateway-ip> (default-route
gateway)`; verify inside the container with `getent hosts zenoh-bridge`.

Health checks, all on the robot:

```bash
# Bridge joined the host DDS graph: one route per discovered entity.
docker compose logs zenoh-bridge | grep -c 'Route .* created'

# Zenoh stays host-internal (loopback + edgex gateway, never 0.0.0.0).
ss -ltn | grep 7447

# Service registered with a network-resolvable base address.
curl -s http://localhost:59881/api/v3/deviceservice/all \
  | python3 -m json.tool | grep -E 'name|baseAddress'

# A peer EdgeX container can call the service back.
docker exec edgex-core-command \
  wget -qO- http://device-robot:59993/api/v3/ping

# The same port is published on the host loopback, matching every other
# EdgeX service; it stays unreachable from the robot's LAN.
curl -s http://localhost:59993/api/v3/ping
```

## Keeper persists configuration on first push

A device service in keeper mode pushes its private configuration into keeper
on first start and keeps the stored values afterwards; later environment
changes do not overwrite existing keys. If the service was ever started with
the wrong `SERVICE_HOST` (for example the image default `localhost`), keeper
holds a stale `Service/Host` and the service binds loopback, so callbacks
fail. Remediate once, then restart:

```bash
docker exec edgex-postgres psql -U postgres -d edgex_db -c \
  "update core_keeper.config
   set value = encode(convert_to('device-robot','UTF8'), 'base64')
   where key = 'edgex/v4/device-robot/Service/Host';"
docker compose restart device-robot
```

On a clean keeper and a correct `.env`, no manual step is needed: the first
push already stores the right value.

## Provisioning the robot device

Devices are admitted through EdgeX core-metadata. A ready-to-use template
ships at
[`cmd/res/devices/wheeltec-bot1.zenoh.yaml.example`](../../cmd/res/devices/wheeltec-bot1.zenoh.yaml.example).
The `Robot` protocol properties name the bridge through the stable
`zenoh-bridge` alias rather than an IP, and bind bridge keys to profile
resources with a CDR codec:

```yaml
protocols:
  Robot:
    Kind: zenoh
    Endpoint: tcp/zenoh-bridge:7447   # stable name, not a raw IP
    Namespace: bot1                    # matches the bridge namespace
    Subscriptions:
      - {Topic: odom,         Resource: PoseJSON,     Type: odometry, MinIntervalMs: 500, MinDelta: 0.01}
      - {Topic: PowerVoltage, Resource: PowerVoltage, Type: float32,  MinIntervalMs: 5000, MinDelta: 0.05}
    Writes:
      - {Topic: cmd_vel,      Resource: Command,      Type: twist}
```

Read codecs: `string`, `bool`, `int32`, `float32`, `float64`, `odometry`.
Write codecs: `twist` (JSON `geometry_msgs/Twist`), `string`
(`std_msgs/String`). The image entrypoint maps `zenoh-bridge` to the
container's default-route gateway at start time, so the same device document
works on any host regardless of its subnet.

### Telemetry throttling

ROS topics publish at control-loop rates (for example odom at 20 Hz) that are
far higher than a cloud platform needs. Each subscription accepts two
optional filters, applied only to northbound emission — the synchronous read
cache always keeps the newest sample:

- `MinIntervalMs` — minimum time between emitted readings for that resource.
  `0` (default) emits every sample; set `500` to cap at 2 Hz.
- `MinDelta` — suppress a reading when the decoded value changed by less than
  the threshold since the last *emitted* reading: absolute difference for
  numeric resources, planar distance in metres and yaw in radians (either one)
  for `odometry`, inequality for booleans/strings. `0` (default) disables it.

Reference values: odom `MinIntervalMs: 500, MinDelta: 0.01`; battery voltage
`MinIntervalMs: 5000, MinDelta: 0.05`. A simulation or closed-loop deployment
sets both back to `0` on the resources it needs at full rate.

To provision over the API, wrap one device object in a JSON array and POST
to `http://<host>:59881/api/v3/device`. A profile already stored in
core-metadata is never overwritten by the service, so after adding a
resource to the profile, delete the stale profile (and its devices first)
and let the service re-upload it on restart.

### Two accepted shapes for Subscriptions/Writes

The connector accepts real JSON arrays (API/YAML provisioning) **and**
JSON-encoded array strings. The string form is required by the EdgeX UI and
northbound forms, whose protocol-property fields only hold text; submitting
a bare string without JSON encoding fails validation with
`Subscriptions must be a list`.

API form (decoded arrays):

```json
"protocols": {
  "Robot": {
    "Kind": "zenoh",
    "Endpoint": "tcp/zenoh-bridge:7447",
    "Namespace": "bot1",
    "Subscriptions": [
      {"Topic": "odom", "Resource": "PoseJSON", "Type": "odometry"}
    ],
    "Writes": [
      {"Topic": "cmd_vel", "Resource": "Command", "Type": "twist"}
    ]
  }
}
```

UI form (the same lists as JSON text inside the `Subscriptions` / `Writes`
property value):

```text
Subscriptions = [{"Topic":"odom","Resource":"PoseJSON","Type":"odometry"},
                 {"Topic":"PowerVoltage","Resource":"PowerVoltage","Type":"float32"}]
Writes        = [{"Topic":"cmd_vel","Resource":"Command","Type":"twist"}]
```

## Operations

```bash
docker compose pull              # upgrade pinned images
docker compose up -d             # recreate changed services
docker compose logs device-robot
docker compose down
```

The bridge needs no privileged mode or mounted DDS sockets: host networking
alone gives it DDS reachability. Never publish port 7447 in an override; the
host-internal bind is part of the security model.

### Stale DDS routes after a network outage

After a host network outage or a ROS 2 node restart, the bridge process can
stay healthy while its route manager fails to rebuild removed routes. The
symptom is a write command returning `200` with nothing arriving on the ROS
topic, while telemetry still flows. Recover by restarting the bridge:

```bash
docker compose restart zenoh-bridge
docker logs zenoh-bridge | grep -c 'Route .* created'   # routes rebuild in seconds
```

The device-service Zenoh session reconnects on its own; no service restart
is needed.

## Air-gapped image loading

When the robot cannot reach a registry, export both images on a connected
workstation and transfer them as Docker image archives:

```bash
# Workstation: build the arm64 device-service image (QEMU buildx builder).
docker buildx build --platform linux/arm64 \
  --build-arg GOPROXY=https://goproxy.cn,direct \
  --build-arg ALPINE_MIRROR=https://mirrors.huaweicloud.com \
  -t ghcr.io/nereidai/nereidrobot:0.0.0-dev \
  --output type=docker,dest=device-robot-arm64.docker.tar .
docker pull --platform linux/arm64 eclipse/zenoh-bridge-ros2dds:1.10.2
docker save eclipse/zenoh-bridge-ros2dds:1.10.2 -o zenoh-bridge-arm64.docker.tar

scp *.docker.tar <robot-user>@<robot-ip>:~/nereidrobot/
```

```bash
# Robot: load the archives; compose then resolves the tags locally.
docker load -i device-robot-arm64.docker.tar
docker load -i zenoh-bridge-arm64.docker.tar
```

The build args above are network hints only; with direct internet access both
stay empty, matching the pristine CI build. A docker-container buildx builder
needs its own registry-mirror configuration, because it does not inherit the
Docker daemon's `registry-mirrors`.
