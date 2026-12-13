// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"encoding/hex"
	"testing"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// Fixed UUID keeps the golden CDR vectors deterministic.
var testGoalUUID = [16]byte{
	0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77,
	0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff,
}

func TestEncodeSendGoalRequestGolden(t *testing.T) {
	t.Parallel()

	goalBody := []byte{0xaa, 0xbb, 0xcc, 0xdd}
	got := encodeSendGoalRequest(testGoalUUID, goalBody)

	// encaps header | zero stamp | empty frame_id (len 1 + NUL + 3 pad) |
	// 16-byte UUID | raw goal body at an 8-aligned stream offset.
	want := "00010000" +
		"0000000000000000" +
		"0100000000000000" +
		"00112233445566778899aabbccddeeff" +
		"aabbccdd"
	if hex.EncodeToString(got) != want {
		t.Fatalf("SendGoal request = %x\nwant %s", got, want)
	}
}

func TestDecodeSendGoalResponse(t *testing.T) {
	t.Parallel()

	accepted := mustHexDecode(t, "00010000010000000000000000000000")
	ok, err := decodeSendGoalResponse(accepted)
	if err != nil || !ok {
		t.Fatalf("accepted response = %v, %v; want true, nil", ok, err)
	}

	rejected := mustHexDecode(t, "00010000000000002a00000000000000")
	ok, err = decodeSendGoalResponse(rejected)
	if err != nil || ok {
		t.Fatalf("rejected response = %v, %v; want false, nil", ok, err)
	}

	if _, err := decodeSendGoalResponse(mustHexDecode(t, "0001000001")); err == nil {
		t.Fatal("truncated SendGoal response must be rejected")
	}
}

func TestEncodeGetResultRequestGolden(t *testing.T) {
	t.Parallel()

	got := encodeGetResultRequest(testGoalUUID)
	want := "0001000000112233445566778899aabbccddeeff"
	if hex.EncodeToString(got) != want {
		t.Fatalf("GetResult request = %x, want %s", got, want)
	}
}

func TestDecodeGetResultResponse(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		hex    string
		status robot.GoalStatus
		body   string
	}{
		{"succeeded with body", "0001000004000000aabbccdd", robot.GoalStatusSucceeded, "aabbccdd"},
		{"canceled empty body", "0001000005000000", robot.GoalStatusCanceled, ""},
		{"unknown wire code", "0001000063000000", robot.GoalStatusUnknown, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			result, err := decodeGetResultResponse(mustHexDecode(t, tc.hex))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if result.status != tc.status {
				t.Fatalf("status = %q, want %q", result.status, tc.status)
			}
			if hex.EncodeToString(result.body) != tc.body {
				t.Fatalf("body = %x, want %s", result.body, tc.body)
			}
		})
	}

	if _, err := decodeGetResultResponse(mustHexDecode(t, "00010000")); err == nil {
		t.Fatal("truncated GetResult response must be rejected")
	}
}

func TestEncodeCancelGoalRequestGolden(t *testing.T) {
	t.Parallel()

	got := encodeCancelGoalRequest(testGoalUUID)
	want := "00010000" +
		"0000000000000000" + // outer header stamp
		"0100000000000000" + // outer empty frame_id
		"01000000" + // goals array length 1 (targeted cancel)
		"0000000000000000" + // GoalInfo header stamp
		"0100000000000000" + // GoalInfo empty frame_id
		"00112233445566778899aabbccddeeff"
	if hex.EncodeToString(got) != want {
		t.Fatalf("CancelGoal request = %x\nwant %s", got, want)
	}
}

func TestDecodeCancelGoalResponse(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		hex  string
		code int8
	}{
		{"0001000000", 0},
		{"0001000002", 2},
	} {
		got, err := decodeCancelGoalResponse(mustHexDecode(t, tc.hex))
		if err != nil || got != tc.code {
			t.Fatalf("return code = %d, %v; want %d", got, err, tc.code)
		}
	}
	if _, err := decodeCancelGoalResponse(mustHexDecode(t, "00010000")); err == nil {
		t.Fatal("truncated CancelGoal response must be rejected")
	}
}

func TestGoalUUIDRoundTripAndV4Shape(t *testing.T) {
	t.Parallel()

	uuid, err := newGoalUUID()
	if err != nil {
		t.Fatalf("newGoalUUID: %v", err)
	}
	if uuid[6]>>4 != 4 {
		t.Fatalf("version nibble = %x, want 4", uuid[6]>>4)
	}
	if uuid[8]>>6 != 2 {
		t.Fatalf("variant bits = %b, want 10", uuid[8]>>6)
	}

	encoded := goalUUIDToHex(testGoalUUID)
	if encoded != "00112233445566778899aabbccddeeff" {
		t.Fatalf("hex = %q", encoded)
	}
	parsed, err := goalUUIDFromHex(encoded)
	if err != nil || parsed != testGoalUUID {
		t.Fatalf("round trip = %x, %v", parsed, err)
	}
	for _, bad := range []string{"", "short", "00112233445566778899aabbccddeefz"} {
		if _, err := goalUUIDFromHex(bad); err == nil {
			t.Fatalf("hex %q must be rejected", bad)
		}
	}
}
