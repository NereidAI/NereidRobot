# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

"""Binary frame decoder for the demo vendor protocol.

The layout deliberately mirrors the shape of the Lite3 high-level state
stream observed on UDP port 43897: one magic byte, a little-endian message
identifier, one battery percentage byte, and one float32 heading. A real
adapter extends this module with every frame identifier it must translate;
the device service never sees any of these vendor structures.
"""

import struct
from dataclasses import dataclass

FRAME_MAGIC = 0x7B
FRAME_FORMAT = "<BHbf"
FRAME_SIZE = struct.calcsize(FRAME_FORMAT)


@dataclass(frozen=True)
class StateFrame:
    """Decoded content of one vendor state frame."""

    message_id: int
    battery_percent: int
    heading: float


def parse_frame(data: bytes) -> StateFrame:
    """Decode one complete vendor frame.

    Malformed input raises ValueError so the process loop can log and skip a
    bad datagram instead of crashing.
    """
    if len(data) < FRAME_SIZE:
        raise ValueError("frame too short: %d bytes, need %d" % (len(data), FRAME_SIZE))
    magic, message_id, battery_percent, heading = struct.unpack(
        FRAME_FORMAT, data[:FRAME_SIZE]
    )
    if magic != FRAME_MAGIC:
        raise ValueError("bad frame magic: 0x%02x" % magic)
    if not 0 <= battery_percent <= 100:
        raise ValueError("battery percent out of range: %d" % battery_percent)
    return StateFrame(
        message_id=message_id,
        battery_percent=battery_percent,
        heading=heading,
    )
