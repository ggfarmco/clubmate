package callpolicy

import (
	"context"
	"sync"
	"time"
)

// The states of an Answer.
const (
	Wait  = "wait"
	Allow = "allow"
	Deny  = "deny"
)

const (
	pollFor   = 25 * time.Second
	silentFor = 45 * time.Second
)

// Answer is what the hook gets for one question.
type Answer struct {
	State string `json:"state"`
	Text  string `json:"text,omitempty"`
}

// Policies keeps the calls that a hook asks about now, and why the hook of a session is off.
type Policies struct {
	mu     sync.Mutex
	checks map[checkKey]*check
	off    map[string]string
}

type checkKey struct{ session, call string }

type check struct {
	done   chan struct{}
	answer Answer
	stop   context.CancelFunc
	silent *time.Timer
}

// Ask gives the answer for a call, or Wait when it is not there yet. The first question starts judge, the later ones wait for the same answer. When the hook asks no more, the context of judge ends.
func (p *Policies) Ask(ctx context.Context, session, call string, own context.Context, judge func(context.Context) Answer) Answer {
	c := p.join(checkKey{session, call}, own, judge)
	select {
	case <-c.done:
		return c.answer
	case <-time.After(pollFor):
	case <-ctx.Done():
	}
	return Answer{State: Wait}
}

func (p *Policies) join(key checkKey, own context.Context, judge func(context.Context) Answer) *check {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.checks[key]; c != nil {
		c.silent.Reset(silentFor)
		return c
	}
	if p.checks == nil {
		p.checks = map[checkKey]*check{}
	}
	ctx, stop := context.WithCancel(own)
	c := &check{done: make(chan struct{}), stop: stop}
	c.silent = time.AfterFunc(silentFor, func() { p.forget(key, c) })
	p.checks[key] = c
	go func() {
		c.answer = judge(ctx)
		close(c.done)
	}()
	return c
}

func (p *Policies) forget(key checkKey, c *check) {
	p.mu.Lock()
	if p.checks[key] == c {
		delete(p.checks, key)
	}
	p.mu.Unlock()
	c.stop()
}

// SetOff keeps why the agent of a session runs no hook of Clubmate. An empty reason says that it does. The result says that the reason moved.
func (p *Policies) SetOff(session, why string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.off[session] == why {
		return false
	}
	if p.off == nil {
		p.off = map[string]string{}
	}
	p.off[session] = why
	if why == "" {
		delete(p.off, session)
	}
	return true
}

func (p *Policies) Off(session string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.off[session]
}
