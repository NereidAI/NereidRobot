# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

"""Process entry point for the L2 sidecar adapter demo.

The process lives on the robot host, outside the NereidRobot device service
repository at deployment time. Its only northbound contract is the Zenoh
keyspace: the keys and CDR payloads it produces are indistinguishable from
traffic emitted by a native ROS 2 node through the ros2dds bridge.

The Zenoh client import is deferred into main() so the pure framing modules
and their unit tests do not need any third-party package installed.
"""

import os
import signal
import socket
import sys

from .cdr import encode_float32, encode_int32
from .frame import StateFrame, parse_frame

SHUTDOWN = False


def _log(message: str) -> None:
    print("lite3-adapter: %s" % message, flush=True)


def _env(key: str, default: str) -> str:
    return os.environ.get(key, default)


def _publish_state(publisher_battery, publisher_heading, frame: StateFrame) -> None:
    # Publishers are key-bound at declaration time; put() takes payload only.
    publisher_battery.put(encode_int32(frame.battery_percent))
    publisher_heading.put(encode_float32(frame.heading))


def main() -> int:
    global SHUTDOWN

    udp_addr = _env("ADAPTER_UDP_ADDR", "0.0.0.0:43897")
    endpoint = _env("ZENOH_ENDPOINT", "tcp/127.0.0.1:7447")
    namespace = _env("ZENOH_NAMESPACE", "bot1")

    # Imported lazily on purpose: see module docstring.
    import zenoh

    # The endpoint value must be a JSON array string, not a bare string.
    config = zenoh.Config()
    config.insert_json5("connect/endpoints", '["%s"]' % endpoint)
    config.insert_json5("scouting/multicast/enabled", "false")
    session = zenoh.open(config)

    publisher_battery = session.declare_publisher("%s/battery" % namespace)
    publisher_heading = session.declare_publisher("%s/heading" % namespace)
    # A liveliness token maps onto the service Connected resource story:
    # its expiry tells consumers the adapter died without a custom heartbeat.
    token = session.liveliness().declare_token("%s/adapter/lite3" % namespace)

    host, port_text = udp_addr.split(":")
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.bind((host, int(port_text)))
    sock.settimeout(1.0)

    def _stop(_signum, _frame):
        global SHUTDOWN
        SHUTDOWN = True

    signal.signal(signal.SIGTERM, _stop)
    signal.signal(signal.SIGINT, _stop)

    _log("listening on %s, zenoh endpoint %s, namespace %s" % (udp_addr, endpoint, namespace))
    while not SHUTDOWN:
        try:
            data, _remote = sock.recvfrom(2048)
        except socket.timeout:
            continue
        except OSError:
            break
        try:
            frame = parse_frame(data)
        except ValueError as error:
            _log("skip malformed frame: %s" % error)
            continue
        _publish_state(publisher_battery, publisher_heading, frame)

    token.undeclare()
    publisher_heading.undeclare()
    publisher_battery.undeclare()
    session.close()
    sock.close()
    _log("stopped")
    return 0


if __name__ == "__main__":
    sys.exit(main())
