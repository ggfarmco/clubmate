package resources

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/proc"
	"clubmate/plugins/agents/internal/hostload"
)

type fakeLoad struct {
	cpu  float64
	mem  float64
	sims []hostload.SimDevice
}

func (f fakeLoad) CPU() float64 { return f.cpu }

func (f fakeLoad) MemFreeGB() float64 { return f.mem }

func (f fakeLoad) BootedSims() []hostload.SimDevice { return f.sims }

func TestStepHolderLivesWithItsProcess(t *testing.T) {
	b := &Board{owned: map[string]bool{"owned": true}}
	start, err := proc.StartTime(os.Getpid())
	require.NoError(t, err)
	assert.False(t, b.gone(Holder{ID: "live", Step: true, PID: os.Getpid(), PIDStart: start}))
	assert.True(t, b.gone(Holder{ID: "reused", Step: true, PID: os.Getpid(), PIDStart: start.Add(-time.Hour)}))
	assert.False(t, b.gone(Holder{ID: "owned", Step: true}))
	assert.True(t, b.gone(Holder{ID: "left", Step: true}))
}

func TestUnreadableSlotStateIsKeptUntilItIsRead(t *testing.T) {
	held := Holder{ID: "ss_1:test", Request: "ss_1", Kind: KindTest, Step: true}
	b := &Board{report: func(string, error) {}}
	b.cfg = Config{Enabled: true, Kinds: []Kind{{ID: KindTest, Max: 1, Count: CountProcesses}}}
	b.host = fakeLoad{mem: 32}
	b.owned = map[string]bool{}
	b.st = state{Holders: []Holder{held}, Waiters: []Waiter{{ID: "w", Kind: KindTest}}}

	b.adopt(t.Context(), state{}, false, errors.New("connection closed"))
	assert.True(t, b.unread)
	assert.Equal(t, []Holder{held}, b.st.Holders)
	assert.False(t, b.grantLocked(time.Now()))
	b.save(t.Context())
}

type memStore struct{}

func (memStore) StorageGet(context.Context, string, any) (bool, error) { return false, nil }

func (memStore) StorageSet(context.Context, string, any) error { return nil }

type liveSessions struct{}

func (liveSessions) Attached(string) time.Time { return time.Time{} }

func (liveSessions) Live(string, time.Time) bool { return true }

func (liveSessions) Holds(string, time.Time, string) bool { return true }

func (liveSessions) Title(string) (string, string, bool) { return "", "", false }

func TestAWaitIsToldOnEachWayOut(t *testing.T) {
	now := time.Now()
	since, polled := now.Add(-time.Minute), now.Add(-30*time.Second)
	waiter := Waiter{ID: "sr_1", Kind: KindTest, Session: "agt_1", Call: "c1", Since: since, LastPoll: now}
	busy := []Holder{{ID: "sr_0:test", Request: "sr_0", Kind: KindTest, Session: "agt_0", Call: "c0", Since: now}}
	quiet := waiter
	quiet.LastPoll = polled
	step := waiter
	step.Step = true
	for name, c := range map[string]struct {
		holders []Holder
		waiter  Waiter
		out     func(t *testing.T, b *Board)
		to      time.Time
		none    bool
	}{
		"granted in its poll": {waiter: waiter, out: func(t *testing.T, b *Board) {
			assert.Equal(t, StateGranted, b.Acquire(t.Context(), Waiter{ID: "sr_1"}, nil).State)
		}},
		"granted when another call ends": {holders: busy, waiter: waiter, out: func(_ *testing.T, b *Board) { b.CallEnded("agt_0", "c0", "") }},
		"denied after the limit": {holders: busy, waiter: waiter, out: func(t *testing.T, b *Board) {
			b.limit = time.Second
			assert.Equal(t, StateDenied, b.Acquire(t.Context(), Waiter{ID: "sr_1"}, nil).State)
		}},
		"slots switched off": {holders: busy, waiter: waiter, out: func(t *testing.T, b *Board) {
			cfg := b.Config()
			cfg.Enabled = false
			_, _, err := b.SetConfig(t.Context(), cfg)
			require.NoError(t, err)
		}},
		"its hook died": {holders: busy, waiter: quiet, to: polled, out: func(t *testing.T, b *Board) {
			b.silent = time.Second
			b.mu.Lock()
			b.settleLocked(now)
			b.mu.Unlock()
			b.save(t.Context())
		}},
		"the plugin restarted": {to: polled, out: func(t *testing.T, b *Board) {
			b.adopt(t.Context(), state{Waiters: []Waiter{quiet}}, true, nil)
		}},
		"a step of a run": {waiter: step, none: true, out: func(t *testing.T, b *Board) { b.Acquire(t.Context(), Waiter{ID: "sr_1"}, nil) }},
	} {
		t.Run(name, func(t *testing.T) {
			var told []goneWait
			b := &Board{
				cfg: defaultConfig(8), host: fakeLoad{mem: 32}, owned: map[string]bool{}, wake: make(chan struct{}),
				store: memStore{}, sessions: liveSessions{}, changed: func() {}, moved: func() {}, report: func(string, error) {},
				left: func(session, call string, from, to time.Time) {
					told = append(told, goneWait{session: session, call: call, from: from, to: to})
				},
				poll: time.Second, tick: time.Second, silent: time.Hour,
			}
			b.cfg.Enabled = true
			b.cfg.Kinds = []Kind{{ID: KindTest, Max: 1, Count: CountProcesses}}
			b.st.Holders = append(b.st.Holders, c.holders...)
			if c.waiter.ID != "" {
				b.st.Waiters = []Waiter{c.waiter}
			}

			c.out(t, b)

			if c.none {
				assert.Empty(t, told)
				return
			}
			require.Len(t, told, 1)
			assert.Equal(t, goneWait{session: "agt_1", call: "c1", from: since, to: told[0].to}, told[0])
			if c.to.IsZero() {
				assert.WithinDuration(t, time.Now(), told[0].to, 20*time.Second)
				return
			}
			assert.Equal(t, c.to, told[0].to)
		})
	}
}
