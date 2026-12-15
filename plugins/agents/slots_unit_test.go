package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/proc"
	"clubmate/internal/testutil"
)

type fakeLoad struct {
	cpu  float64
	mem  float64
	sims []simDevice
}

func (f fakeLoad) CPU() float64 { return f.cpu }

func (f fakeLoad) MemFreeGB() float64 { return f.mem }

func (f fakeLoad) BootedSims() []simDevice { return f.sims }

func TestHungSimctlIsKilledWithItsChildAndOneRefreshRuns(t *testing.T) {
	dir := t.TempDir()
	starts := filepath.Join(dir, "starts")
	script := "#!/bin/sh\necho x >> " + starts + "\nsleep 300 &\nexec sleep 300\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "xcrun"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := simsTimeout
	simsTimeout = time.Second
	t.Cleanup(func() { simsTimeout = old })

	m := &machineLoad{}
	done := make(chan struct{})
	go func() {
		m.refreshSims(time.Now(), 0)
		close(done)
	}()
	testutil.Eventually(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.refreshing
	}, 5*time.Second)
	m.refreshSims(time.Now(), 0)
	testutil.Eventually(t, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, 10*time.Second)

	raw, err := os.ReadFile(starts)
	require.NoError(t, err)
	assert.Equal(t, "x\n", string(raw))
	assert.Nil(t, m.BootedSims())
}

func TestStepHolderLivesWithItsProcess(t *testing.T) {
	a := &app{}
	b := &slotBoard{owned: map[string]bool{"owned": true}}
	start, err := proc.StartTime(os.Getpid())
	require.NoError(t, err)
	assert.False(t, a.holderGone(b, slotHolder{ID: "live", Step: true, PID: os.Getpid(), PIDStart: start}))
	assert.True(t, a.holderGone(b, slotHolder{ID: "reused", Step: true, PID: os.Getpid(), PIDStart: start.Add(-time.Hour)}))
	assert.False(t, a.holderGone(b, slotHolder{ID: "owned", Step: true}))
	assert.True(t, a.holderGone(b, slotHolder{ID: "left", Step: true}))
}

func TestUnreadableSlotStateIsKeptUntilItIsRead(t *testing.T) {
	a := &app{}
	held := slotHolder{ID: "ss_1:test", Request: "ss_1", Kind: kindTest, Step: true}
	b := &a.resources
	b.cfg = slotConfig{Enabled: true, Kinds: []slotKind{{ID: kindTest, Max: 1, Count: countProcesses}}}
	b.host = fakeLoad{mem: 32}
	b.owned = map[string]bool{}
	b.st = slotState{Holders: []slotHolder{held}, Waiters: []slotWaiter{{ID: "w", Kind: kindTest}}}

	a.adoptSlotState(t.Context(), slotState{}, false, errors.New("connection closed"))
	assert.True(t, b.unread)
	assert.Equal(t, []slotHolder{held}, b.st.Holders)
	assert.False(t, b.grantLocked(time.Now()))
	a.saveSlots(t.Context())
}
