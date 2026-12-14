package graphs

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type slowStore struct {
	mu      sync.Mutex
	saved   []string
	entered atomic.Int32
	release chan struct{}
}

func (s *slowStore) Save(_ context.Context, r *Run) error {
	s.entered.Add(1)
	<-s.release
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, r.Moves[len(r.Moves)-1].Step.Note)
	return nil
}

func (s *slowStore) Remove(context.Context, *Run) error { return nil }

func (s *slowStore) notes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.saved...)
}

func TestRunsAnswerWhileARunSaveWaitsOnStorageAndTheLastSaveHasTheNewestState(t *testing.T) {
	a, _, _, r := stepApp(t)
	live := a.runs[r.ID]
	live.fire(0, 0, a.now())
	move := len(live.Moves) - 1
	live.Moves[move].Step = &StepMove{Status: stepRunning, Command: "make test"}
	store := &slowStore{release: make(chan struct{})}
	a.store = store
	go a.stepNote(t.Context(), r.ID, move, "first")
	testutil.Eventually(t, func() bool { return store.entered.Load() == 1 }, 5*time.Second)

	var answered atomic.Bool
	go func() {
		(&Engine{a: a}).Runs(r.Workspace)
		answered.Store(true)
	}()
	testutil.Eventually(t, answered.Load, 5*time.Second)

	go a.stepNote(t.Context(), r.ID, move, "second")
	testutil.Eventually(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return live.Moves[move].Step.Note == "second"
	}, 5*time.Second)
	close(store.release)
	testutil.Eventually(t, func() bool { return len(store.notes()) == 2 }, 5*time.Second)
	notes := store.notes()
	require.Len(t, notes, 2)
	assert.Equal(t, "second", notes[1])
}
