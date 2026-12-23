package main

import (
	"os"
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

func TestALimitPastTheDeadlineGivesTheLaterTime(t *testing.T) {
	e, clk := newClockEnv(t)
	b := e.a.testBoard(t)
	e.a.waitAtGate(t, b)
	until := clk.now().Add(3 * time.Hour)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &until} })

	e.tick()

	needs := e.a.needList(testWS)
	require.Len(t, needs, 1)
	assert.Equal(t, &until, needs[0].Deadline)
	assert.Equal(t, "Fable decides "+onTime(until, clk.now()), needs[0].Wait)

	e.fx.Set(func(f *fakeExecutor) { delete(f.Caps, runtimeClaude) })
	e.tick()

	assert.True(t, e.a.needList(testWS)[0].Deadline.Before(until))
}

func TestDeciderPromptOfAFixedThread(t *testing.T) {
	at := time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)
	b := developmentBoard()
	step, _ := stepOf(b, "merge")
	in := deciderInput{
		Request: Request{ID: "fr_1", Kind: requestGate},
		Card:    Card{Number: 3, Title: "Add a login", Text: "A login page", AcceptWhen: "I can log in", ResultRun: "fs_dev"},
		Board:   b,
		Step:    step,
		Who:     participant{Name: "Fable (model)"},
		Stat:    DiffStat{Files: 1, Added: 3, Removed: 1},
		Patch:   "+login",
		Thread: []Entry{
			{Kind: entryPost, By: "agent:fa_1", Step: "dev", At: at, Text: "for QA\n\nChanged: Login works"},
			{Kind: entryMove, By: "agent:fa_1", From: "dev", To: "qa", At: at},
			{Kind: entryPost, By: "agent:fa_2", Step: "qa", At: at, Text: "tested"},
			{Kind: entryMove, By: "agent:fa_2", From: "qa", To: "merge", At: at},
		},
	}
	golden, err := os.ReadFile("testdata/decider-prompt.txt")
	require.NoError(t, err)

	assert.Equal(t, string(golden), deciderPrompt(in))
}
