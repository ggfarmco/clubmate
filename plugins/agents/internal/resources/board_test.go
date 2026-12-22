package resources

import (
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
