// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"context"
	"errors"
	"testing"
	"time"

	tinyzenoh "github.com/shabunin/tiny-zenoh-go/zenoh"

	"github.com/edgexfoundry/device-robot/internal/robot"
)

// fakeSession is the broker-free test double for the zenohSession seam.
// Each test programs the replies it wants and inspects the recorded calls.
type fakeSession struct {
	gets       []fakeGet
	putKeys    []string
	routers    []tinyzenoh.ZID
	getErr     error
	replies    []tinyzenoh.Reply
	replyByKey map[string][]tinyzenoh.Reply
	closed     bool
	subs       []string
}

type fakeGet struct {
	selector string
	payload  []byte
	timeout  time.Duration
}

func (f *fakeSession) Put(key string, payload []byte, _ ...tinyzenoh.PutOption) error {
	f.putKeys = append(f.putKeys, key)
	return nil
}

func (f *fakeSession) DeclareSubscriber(keyExpr string, _ func(tinyzenoh.Sample), _ ...tinyzenoh.SubscriberOption) (*tinyzenoh.Subscriber, error) {
	f.subs = append(f.subs, keyExpr)
	return nil, nil
}

func (f *fakeSession) queryCDR(selector string, payload []byte, timeout time.Duration) (<-chan tinyzenoh.Reply, error) {
	f.gets = append(f.gets, fakeGet{selector: selector, payload: append([]byte(nil), payload...), timeout: timeout})
	if f.getErr != nil {
		return nil, f.getErr
	}
	replies := f.replies
	if f.replyByKey != nil {
		replies = f.replyByKey[selector]
	}
	ch := make(chan tinyzenoh.Reply, len(replies))
	for _, reply := range replies {
		ch <- reply
	}
	close(ch)
	return ch, nil
}

func (f *fakeSession) RoutersZID() []tinyzenoh.ZID { return f.routers }

func (f *fakeSession) Close() error {
	f.closed = true
	return nil
}

func newQueryConnector(fake *fakeSession) *Connector {
	return &Connector{
		kind:    "zenoh",
		session: fake,
		last:    make(map[string]robot.Reading),
	}
}

func TestQueryReturnsFirstReply(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replies: []tinyzenoh.Reply{
			{Sample: &tinyzenoh.Sample{Payload: []byte{0x00, 0x01, 0x00, 0x00, 0x2a}}},
		},
	}
	c := newQueryConnector(fake)

	got, err := c.query(context.Background(), "bot1/add_two_ints",
		[]byte{0x00, 0x01, 0x00, 0x00, 0x28}, 3*time.Second)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if string(got) != string([]byte{0x00, 0x01, 0x00, 0x00, 0x2a}) {
		t.Fatalf("reply payload = %v, want the exact sample bytes", got)
	}
	if len(fake.gets) != 1 {
		t.Fatalf("expected one Get, got %d", len(fake.gets))
	}
	call := fake.gets[0]
	if call.selector != "bot1/add_two_ints" {
		t.Fatalf("selector = %q", call.selector)
	}
	if call.timeout != 3*time.Second {
		t.Fatalf("timeout = %v, want 3s", call.timeout)
	}
}

func TestQuerySurfacesReplyError(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{
		replies: []tinyzenoh.Reply{
			{Err: &tinyzenoh.ReplyError{Payload: []byte("Timeout")}},
		},
	}
	c := newQueryConnector(fake)

	if _, err := c.query(context.Background(), "bot1/missing", nil, time.Second); err == nil {
		t.Fatal("query with an error reply must fail")
	}
}

func TestQueryFailsOnEmptyReplySet(t *testing.T) {
	t.Parallel()

	// A closed channel with no replies is the library's no-queryable /
	// timeout shape; the connector must report it instead of blocking.
	fake := &fakeSession{replies: nil}
	c := newQueryConnector(fake)

	if _, err := c.query(context.Background(), "bot1/missing", nil, time.Second); err == nil {
		t.Fatal("query with no replies must fail")
	}
}

func TestQueryHonorsContextCancellation(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{}
	// Never close the reply channel: only context cancellation can unblock.
	ch := make(chan tinyzenoh.Reply)
	fake.replies = nil
	c := newQueryConnector(fake)
	// Replace the channel the connector sees through a dedicated slow double.
	slow := &slowSession{ch: ch}
	c.session = slow

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	if _, err := c.query(ctx, "bot1/late", nil, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("query did not return promptly after cancellation")
	}
}

func TestQueryWrapsTransportError(t *testing.T) {
	t.Parallel()

	fake := &fakeSession{getErr: errors.New("session closed")}
	c := newQueryConnector(fake)

	if _, err := c.query(context.Background(), "bot1/x", nil, time.Second); err == nil {
		t.Fatal("Get transport error must be wrapped and returned")
	}
}

// slowSession answers with a channel that never produces a reply, so the
// cancellation path is exercised independently of timeout handling.
type slowSession struct {
	fakeSession
	ch chan tinyzenoh.Reply
}

func (s *slowSession) queryCDR(string, []byte, time.Duration) (<-chan tinyzenoh.Reply, error) {
	return s.ch, nil
}
