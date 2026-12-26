package rpc

import (
	"context"
	"errors"
	"sync"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
)

const (
	subscriptionPrefix = "sub"

	kindBus    = "bus"
	kindUI     = "ui"
	kindScreen = "screen"
)

var (
	errUnknownSubscription  = errors.New("unknown subscription")
	errConnClosed           = errors.New("connection closed")
	errTooManySubscriptions = errors.New("too many subscriptions")
)

type forwardFunc func(subscription string, done <-chan struct{})

type subscriptions struct {
	mu      sync.Mutex
	closed  bool
	entries map[string]*subscriptionEntry
	wg      sync.WaitGroup
}

type subscriptionEntry struct {
	kind     string
	value    any
	stop     func()
	done     chan struct{}
	finished chan struct{}
}

type openScreen struct {
	sub *sdui.ScreenSub
	at  contract.Place
}

type liveScreen struct {
	sub    *sdui.LiveSub
	at     contract.Place
	hidden bool
}

type subscriptionsKey struct{}

type connKey struct{}

func newSubscriptions() *subscriptions {
	return &subscriptions{entries: map[string]*subscriptionEntry{}}
}

func (r *subscriptions) add(kind string, stop func(), forward forwardFunc) (string, error) {
	return r.addValue(kind, nil, 0, stop, forward)
}

func (r *subscriptions) addValue(kind string, value any, limit int, stop func(), forward forwardFunc) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		stop()
		return "", errConnClosed
	}
	if r.fullLocked(kind, limit) {
		stop()
		return "", errTooManySubscriptions
	}
	sid := id.New(subscriptionPrefix)
	e := &subscriptionEntry{kind: kind, value: value, stop: stop, done: make(chan struct{}), finished: make(chan struct{})}
	r.entries[sid] = e
	r.wg.Go(func() {
		defer r.remove(sid)
		defer close(e.finished)
		defer e.stop()
		forward(sid, e.done)
	})
	return sid, nil
}

func (r *subscriptions) places() []contract.Place {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []contract.Place
	for _, e := range r.entries {
		switch shown := e.value.(type) {
		case openScreen:
			out = append(out, shown.at)
		case liveScreen:
			if !shown.hidden {
				out = append(out, shown.at)
			}
		}
	}
	return out
}

func (r *subscriptions) screen(sid string) (*sdui.ScreenSub, error) {
	value, _ := r.value(kindScreen, sid)
	shown, ok := value.(openScreen)
	if !ok {
		return nil, errUnknownSubscription
	}
	return shown.sub, nil
}

func (r *subscriptions) live(sid string) (*sdui.LiveSub, error) {
	value, _ := r.value(kindScreen, sid)
	shown, ok := value.(liveScreen)
	if !ok {
		return nil, errUnknownSubscription
	}
	return shown.sub, nil
}

func (r *subscriptions) value(kind, sid string) (any, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[sid]
	if !ok || e.kind != kind {
		return nil, false
	}
	return e.value, true
}

func (r *subscriptions) cancel(kind, sid string) error {
	r.mu.Lock()
	e, ok := r.entries[sid]
	if !ok || e.kind != kind {
		r.mu.Unlock()
		return errUnknownSubscription
	}
	delete(r.entries, sid)
	r.mu.Unlock()
	e.end()
	return nil
}

func (r *subscriptions) closeAll() {
	r.mu.Lock()
	r.closed = true
	entries := r.entries
	r.entries = nil
	r.mu.Unlock()
	for _, e := range entries {
		e.end()
	}
	r.wg.Wait()
}

func (r *subscriptions) remove(sid string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.entries, sid)
}

func (r *subscriptions) full(kind string, limit int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fullLocked(kind, limit)
}

func (r *subscriptions) fullLocked(kind string, limit int) bool {
	if limit <= 0 {
		return false
	}
	n := 0
	for _, e := range r.entries {
		if e.kind == kind {
			n++
		}
	}
	return n >= limit
}

func (e *subscriptionEntry) end() {
	close(e.done)
	e.stop()
	<-e.finished
}

func withSubscriptions(ctx context.Context, r *subscriptions) context.Context {
	return context.WithValue(ctx, subscriptionsKey{}, r)
}

func subscriptionsFrom(ctx context.Context) *subscriptions {
	r, _ := ctx.Value(subscriptionsKey{}).(*subscriptions)
	return r
}

func withConn(ctx context.Context, conn *jsonrpc2.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, conn)
}

func connFrom(ctx context.Context) *jsonrpc2.Conn {
	conn, _ := ctx.Value(connKey{}).(*jsonrpc2.Conn)
	return conn
}
