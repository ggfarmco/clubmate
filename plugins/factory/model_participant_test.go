package main

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type syncClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *syncClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *syncClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func newClockEnv(t *testing.T) (*pullEnv, *syncClock) {
	clk := &syncClock{at: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)}
	e := &pullEnv{t: t, kv: newMemKV(), fx: newFakeExecutor(), host: &fakeHost{pages: map[string]string{}, dots: map[string]int{}}}
	e.a = newTestAppOn(t, e.kv, clk.now)
	e.a.wire(e.fx, e.host)
	t.Cleanup(e.a.stopWork)
	e.a.startLoop()
	return e, clk
}

func (f *fakeExecutor) Answered() []fakeAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeAnswer(nil), f.Answers...)
}

func (e *pullEnv) tick() {
	e.a.tick(e.t.Context(), testWS)
}

func TestCodexModelDeciderRunsOnCodex(t *testing.T) {
	e, clk := newClockEnv(t)
	b := e.a.testBoard(t)
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error {
		b.Steps[1].Gate.Fallback.To = "model:codex/gpt-5.5"
		return nil
	})
	require.NoError(t, err)
	e.a.waitAtGate(t, b)
	until := clk.now().Add(5 * time.Hour)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &until} })

	clk.advance(61 * time.Minute)
	e.tick()

	s := e.starts(1)[0]
	assert.Equal(t, "codex", s.Runtime)
	assert.Equal(t, "gpt-5.5", s.Model)
}
