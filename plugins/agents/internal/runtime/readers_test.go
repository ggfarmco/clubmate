package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"clubmate/internal/testutil"
	"clubmate/plugins/agents/harness"
)

// copyConn is an agent that remembers which threads are open.
type copyConn struct {
	harness.Conn
	mu   sync.Mutex
	made int
	open map[string]bool
	hold chan struct{} // while set, a close waits for it
}

func (c *copyConn) Open(_ context.Context, in harness.OpenInput) (harness.Opened, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	thread := in.Resume
	if thread == "" {
		c.made++
		thread = fmt.Sprintf("copy-%d", c.made)
	}
	c.open[thread] = true
	return harness.Opened{SessionID: thread}, nil
}

func (c *copyConn) Set(context.Context, string, harness.Option) ([]harness.ConfigOption, error) {
	return nil, nil
}

func (c *copyConn) Prompt(_ context.Context, thread string, _ harness.Prompt) (harness.Ended, error) {
	if !c.isOpen(thread) {
		return harness.Ended{}, harness.ErrNoSession
	}
	return harness.Ended{}, nil
}

func (c *copyConn) Close(_ context.Context, thread string, _ bool) error {
	c.mu.Lock()
	hold := c.hold
	c.mu.Unlock()
	if hold != nil {
		<-hold
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.open, thread)
	return nil
}

func (c *copyConn) Done() <-chan struct{} { return nil }

func (c *copyConn) isOpen(thread string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.open[thread]
}

func (c *copyConn) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.open)
}

func TestOnlyFreeCopiesOverTheLimitClose(t *testing.T) {
	conn := &copyConn{open: map[string]bool{}}
	r := NewReaders(ReaderPorts{
		Start: func(context.Context, ReaderKey, harness.Events) (ServiceProcess, error) {
			return ServiceProcess{Conn: conn, Stop: func() {}}, nil
		},
		Window: func(string, string) int { return 0 },
	})
	defer r.Close()
	open := func(thread string) OpenedCopy {
		c, err := r.Open(t.Context(), Copy{Source: "author", Thread: thread, Past: func(context.Context) (Past, error) { return Past{}, nil }})
		if err != nil {
			t.Error(err)
		}
		return c
	}
	busy := open("")
	var free []string
	for range readerSpare + 2 {
		c := open("")
		free = append(free, c.Thread)
		c.Free()
	}
	testutil.Eventually(t, func() bool { return conn.count() == readerSpare+1 }, 5*time.Second)
	if !conn.isOpen(busy.Thread) || conn.isOpen(free[0]) || conn.isOpen(free[1]) {
		t.Errorf("open: %v, want the busy one and not the two that are free for the longest time", conn.open)
	}

	// A question comes while its copy goes away: the copy opens again after the close.
	conn.mu.Lock()
	conn.hold = make(chan struct{})
	conn.mu.Unlock()
	open("").Free()
	again := make(chan OpenedCopy, 1)
	go func() { again <- open(free[2]) }()
	testutil.Never(t, func() bool { return len(again) > 0 }, 50*time.Millisecond)
	close(conn.hold)
	c := <-again
	if _, err := r.Ask(t.Context(), c.Thread, nil, func(json.RawMessage) {}); err != nil {
		t.Error(err)
	}
	c.Free()
	busy.Free()
}
