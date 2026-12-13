# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

"""Minimal CDR encoders for the standard ROS 2 messages the sidecar emits.

Only the three scalar std_msgs types needed by the demo are implemented. The
byte layout matches what the Go service decoders expect: a four-byte
little-endian CDR encapsulation header (00 01 00 00) followed immediately by
the message body, with body alignment relative to the body start.
"""

import struct

CDR_LE_HEADER = b"\x00\x01\x00\x00"
INT32_MIN = -(2**31)
INT32_MAX = 2**31 - 1


def encode_bool(value: bool) -> bytes:
    """Encode std_msgs/Bool: header plus one boolean byte."""
    return CDR_LE_HEADER + (b"\x01" if value else b"\x00")


def encode_int32(value: int) -> bytes:
    """Encode std_msgs/Int32: header plus one little-endian int32."""
    if not INT32_MIN <= value <= INT32_MAX:
        raise ValueError("int32 value out of range: %d" % value)
    return CDR_LE_HEADER + struct.pack("<i", value)


def encode_float32(value: float) -> bytes:
    """Encode std_msgs/Float32: header plus one little-endian float32."""
    return CDR_LE_HEADER + struct.pack("<f", value)
