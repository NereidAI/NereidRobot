// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	tinyzenoh "github.com/shabunin/tiny-zenoh-go/zenoh"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

const mapTriggerKey = "bot1/mapping_commander/map_save"

func encodeTriggerResponse(success bool, message string) []byte {
	buf := append([]byte(nil), cdrLEHeader[:]...)
	if success {
		buf = append(buf, 1)
	} else {
		buf = append(buf, 0)
	}
	// The uint32 string length is aligned at CDR stream offset 4.
	buf = append(buf, 0, 0, 0)
	//nolint:gosec // G115: test response messages are tiny constants.
	length := uint32(len(message) + 1)
	buf = binary.LittleEndian.AppendUint32(buf, length)
	buf = append(buf, message...)
	buf = append(buf, 0)
	return buf
}

func triggerReply(payload []byte) tinyzenoh.Reply {
	return tinyzenoh.Reply{Sample: &tinyzenoh.Sample{Payload: payload}}
}

func newTriggerConnector(fake *fakeSession) *Connector {
	c := newQueryConnector(fake)
	c.cfg.writes = map[string]writeMapping{
		"MapSave": {
			resource: "MapSave",
			keyExpr:  mapTriggerKey,
			codec:    writeCodecTrigger,
			timeout:  60 * time.Second,
		},
	}
	return c
}

func TestTriggerWriteChecksRobotResponse(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replyByKey: map[string][]tinyzenoh.Reply{
			mapTriggerKey: {triggerReply(encodeTriggerResponse(true, `{"version":3}`))},
		},
	}
	c := newTriggerConnector(fake)

	if err := c.Write(context.Background(), robot.Command{Resource: "MapSave", Payload: `{}`}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if len(fake.gets) != 1 {
		t.Fatalf("queries = %d, want 1", len(fake.gets))
	}
	call := fake.gets[0]
	if call.selector != mapTriggerKey || call.timeout != 60*time.Second {
		t.Fatalf("call = %+v", call)
	}
	if len(call.payload) != len(cdrLEHeader) {
		t.Fatalf("Trigger request must be only the CDR header, got %x", call.payload)
	}
}

func TestTriggerWriteReturnsRobotFailureMessage(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replyByKey: map[string][]tinyzenoh.Reply{
			mapTriggerKey: {triggerReply(encodeTriggerResponse(false, "navigation is active"))},
		},
	}
	c := newTriggerConnector(fake)

	err := c.Write(context.Background(), robot.Command{Resource: "MapSave", Payload: ""})
	if err == nil || !strings.Contains(err.Error(), "navigation is active") {
		t.Fatalf("expected robot failure reason, got %v", err)
	}
}

func TestTriggerWriteRejectsArguments(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{}
	c := newTriggerConnector(fake)

	err := c.Write(context.Background(), robot.Command{
		Resource: "MapSave", Payload: `{"site":"site-a"}`,
	})
	if err == nil {
		t.Fatal("Trigger takes no arguments; unexpected payload must be rejected")
	}
	if len(fake.gets) != 0 {
		t.Fatal("invalid trigger payload reached the network")
	}
}

func TestDecodeTriggerResponseRejectsMalformedCDR(t *testing.T) {
	t.Parallel()

	if _, _, err := decodeTriggerResponse([]byte{0, 1, 0, 0, 1}); err == nil {
		t.Fatal("missing response message must be rejected")
	}
}
