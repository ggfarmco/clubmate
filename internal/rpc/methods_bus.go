package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/access"
	"clubmate/internal/bus"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
)

const (
	notifyBusEvent  = "bus.event"
	notifyBusClosed = "bus.closed"
)

var (
	errNoBus         = errors.New("event bus not configured")
	errEmptyConsumer = errors.New("consumer is required")
)

type publishParams struct {
	Topic   string          `json:"topic"`
	Payload json.RawMessage `json:"payload"`
}

type cursorParams struct {
	Consumer string `json:"consumer"`
	Seq      int64  `json:"seq"`
}

type seqResult struct {
	Seq int64 `json:"seq"`
}

type headResult struct {
	Seq    int64 `json:"seq"`
	Oldest int64 `json:"oldest"`
}

type busEventParams struct {
	Subscription string    `json:"subscription"`
	Event        bus.Event `json:"event"`
}

type closedParams struct {
	Subscription string `json:"subscription"`
	Error        string `json:"error"`
}

func (s *Server) busMethods() map[string]handlerFunc {
	b := s.bus
	methods := map[string]handlerFunc{
		"bus.publish": method(func(ctx context.Context, p publishParams) (bus.Event, error) {
			e, err := b.Publish(ctx, p.Topic, CallerFrom(ctx).String(), p.Payload)
			if err == nil {
				s.activities.record(e)
			}
			return e, err
		}),
		"bus.read": method(func(ctx context.Context, p contract.ReadBusParams) ([]bus.Event, error) {
			events, err := b.Read(ctx, p.Pattern, p.After, p.Limit)
			return lists.NonNil(events), err
		}),
		"bus.head": method(func(ctx context.Context, _ empty) (headResult, error) {
			oldest, err := b.Oldest(ctx)
			return headResult{Seq: b.Head(), Oldest: oldest}, err
		}),
		"bus.subscribe": method(func(ctx context.Context, p contract.SubscribeParams) (contract.Subscription, error) {
			if fromFar(ctx) {
				right, open := farTopics[p.Pattern]
				if !open || access.Check(lineFrom(ctx).who(), right, nil) != nil {
					return contract.Subscription{}, fmt.Errorf("%w: topic %q is not open to another device", ErrDenied, p.Pattern)
				}
			}
			sub, err := b.Subscribe(p.Pattern, p.After)
			if err != nil {
				return contract.Subscription{}, err
			}
			sid, err := subscriptionsFrom(ctx).add(kindBus, sub.Close, forwardBus(ctx, connFrom(ctx), sub))
			return contract.Subscription{Subscription: sid}, err
		}),
		"bus.unsubscribe": method(func(ctx context.Context, p contract.Subscription) (empty, error) {
			return empty{}, subscriptionsFrom(ctx).cancel(kindBus, p.Subscription)
		}),
		"bus.cursor.get": method(func(ctx context.Context, p cursorParams) (seqResult, error) {
			if p.Consumer == "" {
				return seqResult{}, errEmptyConsumer
			}
			seq, err := b.Cursor(ctx, consumerName(ctx, p.Consumer))
			return seqResult{Seq: seq}, err
		}),
		"bus.cursor.set": method(func(ctx context.Context, p cursorParams) (empty, error) {
			if p.Consumer == "" {
				return empty{}, errEmptyConsumer
			}
			return empty{}, b.SetCursor(ctx, consumerName(ctx, p.Consumer), p.Seq)
		}),
	}
	if b == nil {
		for name := range methods {
			methods[name] = busUnavailable
		}
	}
	return methods
}

func busUnavailable(context.Context, *json.RawMessage) (any, error) {
	return nil, errNoBus
}

func consumerName(ctx context.Context, consumer string) string {
	if c := CallerFrom(ctx); c.IsPlugin() {
		return c.String() + "/" + consumer
	}
	return consumer
}

func forwardBus(ctx context.Context, conn *jsonrpc2.Conn, sub *bus.Subscription) forwardFunc {
	return func(sid string, done <-chan struct{}) {
		for {
			select {
			case <-done:
				return
			case e, ok := <-sub.C():
				if !ok {
					notifyDropped(ctx, conn, notifyBusClosed, sid, sub.Err())
					return
				}
				if !queueFrom(ctx).notify(ctx, done, conn, notifyBusEvent, busEventParams{Subscription: sid, Event: e}) {
					return
				}
			}
		}
	}
}

func notifyDropped(ctx context.Context, conn *jsonrpc2.Conn, method, sid string, err error) {
	if err == nil {
		return
	}
	_ = conn.Notify(ctx, method, closedParams{Subscription: sid, Error: err.Error()})
}
