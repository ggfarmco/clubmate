package tuihost

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

type Conn interface {
	Close()
	Alive() bool
}

type Unsaved interface {
	Modified() ([]string, error)
}

type Saver interface {
	SaveAll() error
}

type NoConn struct{}

func (NoConn) Close() {}

func (NoConn) Alive() bool { return true }

type key struct {
	workspace string
	root      string
}

const (
	PhaseStarting = "starting"
	PhaseRunning  = "running"
	PhaseExited   = "exited"
)

type Info struct {
	Root    string `json:"root"`
	Session string `json:"session"`
	State   string `json:"state"`
}

type InstancesEvent struct {
	Workspace string `json:"workspace"`
	Instances []Info `json:"instances"`
}

type Instance[C Conn, X any] struct {
	ID      string
	Root    string
	X       X
	life    lifeLock
	mu      sync.Mutex
	session string
	client  C
	has     bool
	autoAt  time.Time
	phase   string
	code    *int
	onReset func(*Instance[C, X])
}

func (e *Instance[C, X]) Lock() {
	e.life.Lock()
}

func (e *Instance[C, X]) Unlock() {
	e.life.Unlock()
}

func (e *Instance[C, X]) LockCtx(ctx context.Context) error {
	return e.life.LockCtx(ctx)
}

func (e *Instance[C, X]) Connected() (C, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.has && e.client.Alive() {
		return e.client, true
	}
	var zero C
	return zero, false
}

func (e *Instance[C, X]) SessionID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.session
}

func (e *Instance[C, X]) setSession(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.session = id
}

func (e *Instance[C, X]) setPhase(phase string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.phase, e.code = phase, nil
}

func (e *Instance[C, X]) info() Info {
	e.mu.Lock()
	defer e.mu.Unlock()
	return Info{Root: e.Root, Session: e.session, State: e.phase}
}

func (e *Instance[C, X]) exitCode() *int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.code
}

func (e *Instance[C, X]) setClient(c C) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.client, e.has = c, true
}

func (e *Instance[C, X]) reset() (C, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.detachLocked()
}

func (e *Instance[C, X]) exited(sessionID string, code *int) (C, bool, bool) {
	e.mu.Lock()
	if e.session != sessionID {
		e.mu.Unlock()
		var zero C
		return zero, false, false
	}
	e.phase, e.code = PhaseExited, code
	c, ok := e.detachLocked()
	e.mu.Unlock()
	return c, ok, true
}

func (e *Instance[C, X]) autoRestart(now time.Time, guard time.Duration) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.autoAt.IsZero() && now.Sub(e.autoAt) < guard {
		return false
	}
	e.autoAt = now
	return true
}

func (e *Instance[C, X]) detachLocked() (C, bool) {
	c, ok := e.client, e.has
	var zero C
	e.client, e.has, e.session = zero, false, ""
	if e.onReset != nil {
		e.onReset(e)
	}
	return c, ok
}

func (e *Instance[C, X]) closeClient() {
	if c, ok := e.reset(); ok {
		c.Close()
	}
}

func lockAll[C Conn, X any](instances []*Instance[C, X]) func() {
	slices.SortFunc(instances, func(x, y *Instance[C, X]) int { return strings.Compare(x.Root, y.Root) })
	for _, e := range instances {
		e.Lock()
	}
	return func() {
		for _, e := range instances {
			e.Unlock()
		}
	}
}

type lifeLock chan struct{}

func (l lifeLock) Lock() {
	l <- struct{}{}
}

func (l lifeLock) Unlock() {
	<-l
}

func (l lifeLock) LockCtx(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case l <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
