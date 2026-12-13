# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

"""Hardware-free tests for the sidecar framing modules.

Run from this directory or the examples/l2-sidecar root:
    python3 -m unittest discover -s tests
No Zenoh library or network access is required.
"""

import struct
import unittest

from adapter.cdr import CDR_LE_HEADER, encode_bool, encode_float32, encode_int32
from adapter.frame import FRAME_MAGIC, parse_frame


class FrameDecoderTest(unittest.TestCase):
    def test_decode_known_frame(self):
        wire = struct.pack("<BHbf", FRAME_MAGIC, 0x0901, 63, 1.5)
        frame = parse_frame(wire)
        self.assertEqual(frame.message_id, 0x0901)
        self.assertEqual(frame.battery_percent, 63)
        self.assertAlmostEqual(frame.heading, 1.5, places=5)

    def test_reject_bad_magic(self):
        wire = struct.pack("<BHbf", 0x00, 0x0901, 63, 1.5)
        with self.assertRaises(ValueError):
            parse_frame(wire)

    def test_reject_short_frame(self):
        with self.assertRaises(ValueError):
            parse_frame(b"\x7b\x01\x09")

    def test_reject_battery_out_of_range(self):
        wire = struct.pack("<BHbf", FRAME_MAGIC, 0x0901, 120, 1.5)
        with self.assertRaises(ValueError):
            parse_frame(wire)


class CDREncoderTest(unittest.TestCase):
    def test_bool_golden_bytes(self):
        self.assertEqual(encode_bool(True), CDR_LE_HEADER + b"\x01")
        self.assertEqual(encode_bool(False), CDR_LE_HEADER + b"\x00")

    def test_int32_golden_bytes(self):
        # -42 as little-endian int32 is d6 ff ff ff.
        self.assertEqual(encode_int32(-42).hex(), "00010000d6ffffff")

    def test_int32_range_guard(self):
        with self.assertRaises(ValueError):
            encode_int32(2**31)

    def test_float32_shape(self):
        payload = encode_float32(11.758)
        self.assertEqual(len(payload), 8)
        self.assertEqual(payload[:4], CDR_LE_HEADER)


if __name__ == "__main__":
    unittest.main()
