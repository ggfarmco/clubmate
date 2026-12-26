package rpc

import (
	"context"
	"errors"
	"net"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/sourcegraph/jsonrpc2"
)

const (
	queueLimit = 4 << 20
	queueRoom  = queueLimit / 4
	queueDrain = time.Second

	stallChecks = 5
)

var errSlowClient = errors.New("the client reads too slowly")

type outqueue struct {
	net.Conn
	stall time.Duration

	mu      sync.Mutex
	pending [][]byte
	size    int
	put     uint64
	sent    uint64
	closing bool
	dead    bool
	wake    chan struct{}
	moved   chan struct{}
	done    chan struct{}
	turn    chan struct{}
}

func newOutqueue(nc net.Conn, stall time.Duration) *outqueue {
	q := &outqueue{Conn: nc, stall: stall, wake: make(chan struct{}, 1), moved: make(chan struct{}), done: make(chan struct{}), turn: make(chan struct{}, 1)}
	go q.run()
	return q
}

func (q *outqueue) Write(p []byte) (int, error) {
	q.mu.Lock()
	if q.closing || q.dead {
		q.mu.Unlock()
		return 0, net.ErrClosed
	}
	if q.size+len(p) > queueLimit && q.waiting(len(p)) > queueLimit {
		q.dead = true
		q.mu.Unlock()
		q.Conn.Close()
		q.nudge()
		return 0, errSlowClient
	}
	q.pending = append(q.pending, slices.Clone(p))
	q.size += len(p)
	q.put++
	q.mu.Unlock()
	q.nudge()
	return len(p), nil
}

func (q *outqueue) Close() error {
	q.mu.Lock()
	q.closing = true
	q.mu.Unlock()
	if half, ok := q.Conn.(interface{ CloseRead() error }); ok {
		_ = half.CloseRead()
	}
	time.AfterFunc(queueDrain, func() { q.Conn.Close() })
	q.nudge()
	return nil
}

func (q *outqueue) nudge() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *outqueue) run() {
	defer close(q.done)
	defer q.Conn.Close()
	for {
		msg, open := q.next()
		if !open {
			return
		}
		if msg == nil {
			<-q.wake
			continue
		}
		err := q.send(msg)
		q.settle(err)
		if err != nil {
			return
		}
	}
}

func (q *outqueue) next() ([]byte, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.dead {
		return nil, false
	}
	if len(q.pending) == 0 {
		return nil, !q.closing
	}
	msg := q.pending[0]
	q.pending[0] = nil
	q.pending = q.pending[1:]
	q.size -= len(msg)
	q.signal()
	return msg, true
}

func (q *outqueue) waiting(next int) int {
	largest := next
	for _, msg := range q.pending {
		largest = max(largest, len(msg))
	}
	return q.size + next - largest
}

func (q *outqueue) signal() {
	close(q.moved)
	q.moved = make(chan struct{})
}

func (q *outqueue) send(msg []byte) error {
	moved := time.Now()
	for len(msg) > 0 {
		if err := q.Conn.SetWriteDeadline(time.Now().Add(q.stall / stallChecks)); err != nil {
			return err
		}
		n, err := q.Conn.Write(msg)
		msg = msg[n:]
		if n > 0 {
			moved = time.Now()
		}
		if err != nil && (!errors.Is(err, os.ErrDeadlineExceeded) || time.Since(moved) >= q.stall) {
			return err
		}
	}
	return nil
}

func (q *outqueue) settle(err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.sent++
	q.dead = q.dead || err != nil
	q.signal()
}

func (q *outqueue) await(done <-chan struct{}, ready func() bool) bool {
	if q == nil {
		return true
	}
	for {
		q.mu.Lock()
		if q.dead || q.closing {
			q.mu.Unlock()
			return false
		}
		if ready() {
			q.mu.Unlock()
			return true
		}
		moved := q.moved
		q.mu.Unlock()
		select {
		case <-moved:
		case <-q.done:
			return false
		case <-done:
			return false
		}
	}
}

func (q *outqueue) awaitRoom(done <-chan struct{}) bool {
	return q.await(done, func() bool { return q.size <= queueRoom })
}

func (q *outqueue) notify(ctx context.Context, done <-chan struct{}, conn *jsonrpc2.Conn, method string, params any) bool {
	if q == nil {
		return conn.Notify(ctx, method, params) == nil
	}
	select {
	case q.turn <- struct{}{}:
		defer func() { <-q.turn }()
	case <-done:
		return false
	}
	return q.awaitRoom(done) && conn.Notify(ctx, method, params) == nil
}

func (q *outqueue) awaitSent(done <-chan struct{}) bool {
	if q == nil {
		return true
	}
	q.mu.Lock()
	upTo := q.put
	q.mu.Unlock()
	return q.await(done, func() bool { return q.sent >= upTo })
}
