<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# L2: out-of-process sidecar demo (Python)

A standalone process that consumes a vendor binary protocol over UDP and
publishes standard ROS-shaped CDR payloads on Zenoh keys. The NereidRobot
service repository is not modified: after the Zenoh boundary, this traffic
looks identical to a native ROS 2 robot behind the ros2dds bridge.

## Layout

- `adapter/frame.py` - vendor frame decoder (demo layout modeled on the
  Lite3 0x0901 high-level state frame);
- `adapter/cdr.py` - std_msgs Bool/Int32/Float32 CDR encoders whose bytes
  match the Go service decoders;
- `adapter/main.py` - process entry point: UDP socket, Zenoh session,
  publishers, liveliness token, signal-driven shutdown;
- `tests/test_adapter.py` - standard-library unittest for framing only.

## Contract the sidecar must keep

- Zenoh keys follow `<namespace>/<topic>` exactly like bridge keys, for
  example `bot1/battery`;
- payloads are plain CDR starting with the `00 01 00 00` little-endian
  encapsulation header;
- a liveliness token represents process health, feeding the Connected
  resource story without a custom heartbeat protocol;
- robot behavior (heartbeat loops, mode handshake, safety logic) stays inside
  this process and never enters the device service.

## Test without any hardware or Zenoh install

```
cd examples/l2-sidecar
python3 -m unittest discover -s tests
```

## Run for real (robot host)

```
python3 -m pip install -r requirements.txt
ZENOH_ENDPOINT=tcp/127.0.0.1:7447 ZENOH_NAMESPACE=bot1 \
  python3 -m adapter.main
```

Package it as its own OCI image or a systemd unit; distribution and lifecycle
use the container platform and EdgeX, not a plugin manager.

## Verification status

The framing modules (`frame.py`, `cdr.py`) and their byte fixtures are unit
tested on the standard library, and those tests stay network-free so they
remain part of the normal test run.

`main.py` was additionally exercised end to end against real Zenoh 1.10.2
(the `eclipse-zenoh` cp39-abi3 wheel and a standalone `zenohd` router),
which is the same release as the deployed ros2dds bridge:

- one valid vendor frame (battery 87, heading 1.5) arrived at the router as
  `bot1/battery` = `0001000057000000` and `bot1/heading` =
  `000100000000c03f`;
- the liveliness token `bot1/adapter/lite3` emitted PUT on startup and
  DELETE after SIGTERM, with the process exiting zero;
- a malformed datagram was logged and skipped without killing the process;
- the two captured payloads decode through the Go service's own
  `decodeInt32`/`decodeFloat32` to exactly 87 and 1.5, proving the
  cross-language CDR contract on real bytes rather than matching fixtures.

The harness used for that run lives outside this repository because it
requires PyPI packages and a router process, both forbidden by the
network-free test policy. Robot-host validation against the deployed bridge
release remains the final deployment step.
