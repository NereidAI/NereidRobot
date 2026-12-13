// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package zenoh

import (
	"context"
	"fmt"
	"time"

	tinyzenoh "github.com/shabunin/tiny-zenoh-go/zenoh"
)

// defaultQueryTimeout bounds a bridge request/reply call when the mapping
// does not specify its own timeout. The bridge forwards the value as the
// Zenoh query timeout.
const defaultQueryTimeout = 5 * time.Second

// zenohSession is the narrow slice of the tiny-zenoh-go Session surface the
// connector depends on. The production client is wrapped by liveSession;
// tests inject a fake so request/reply and action contracts run without a
// broker. Keeping CDR encoding inside queryCDR (rather than exposing the
// library's functional options) lets fakes assert plain domain arguments.
type zenohSession interface {
	Put(key string, payload []byte, opts ...tinyzenoh.PutOption) error
	DeclareSubscriber(keyExpr string, handler func(tinyzenoh.Sample), opts ...tinyzenoh.SubscriberOption) (*tinyzenoh.Subscriber, error)
	queryCDR(selector string, payload []byte, timeout time.Duration) (<-chan tinyzenoh.Reply, error)
	RoutersZID() []tinyzenoh.ZID
	Close() error
}

// liveSession adapts the concrete tiny-zenoh-go Session to zenohSession,
// fixing the CDR encoding and per-query timeout for every request/reply call.
type liveSession struct {
	*tinyzenoh.Session
}

func (l liveSession) queryCDR(selector string, payload []byte, timeout time.Duration) (<-chan tinyzenoh.Reply, error) {
	return l.Get(selector,
		tinyzenoh.WithPayload(payload, tinyzenoh.EncodingApplicationCDR),
		tinyzenoh.WithTimeout(timeout),
	)
}

// query performs one CDR request/reply call against a bridge queryable and
// returns the first successful reply payload. A reply error, an empty reply
// set (no matching queryable or a Zenoh timeout), and context cancellation
// are all surfaced as errors. The reply channel is always drained so the
// library can release its internal buffers.
func (c *Connector) query(ctx context.Context, keyExpr string, payload []byte, timeout time.Duration) ([]byte, error) {
	if timeout <= 0 {
		timeout = defaultQueryTimeout
	}
	replies, err := c.session.queryCDR(keyExpr, payload, timeout)
	if err != nil {
		return nil, fmt.Errorf("query %s: %w", keyExpr, err)
	}

	drained := make(chan struct{})
	go func() {
		for range replies {
		}
		close(drained)
	}()

	select {
	case <-ctx.Done():
		go func() { <-drained }()
		return nil, fmt.Errorf("query %s: %w", keyExpr, ctx.Err())
	case reply, ok := <-replies:
		if !ok {
			<-drained
			return nil, fmt.Errorf("query %s: no reply before timeout", keyExpr)
		}
		sample, err := reply.Result()
		if err != nil {
			return nil, fmt.Errorf("query %s: %w", keyExpr, err)
		}
		return sample.Payload, nil
	}
}
