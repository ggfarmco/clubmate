package main

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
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

func (e *pullEnv) verdict(run, request, verdict, step, notes string) (gateReply, error) {
	args := verdictArgs{Request: request, Verdict: verdict, Step: step, Notes: notes}
	cmd := agentCmd(args)
	cmd.Caller = "agt_" + run
	out, err := verdictCommand(e.a, e.t.Context(), cmd, args)
	if err != nil {
		return gateReply{}, err
	}
	return out.(gateReply), nil
}

func (e *pullEnv) lastEntry(card string) Entry {
	entries := e.a.tl.list(testWS, card, 0, 1000)
	require.NotEmpty(e.t, entries)
	return entries[len(entries)-1]
}

func TestFallbackModelDecidesAfterTheDeadline(t *testing.T) {
	e, clk := newClockEnv(t)
	c, r := e.a.waitAtGate(t, e.a.testBoard(t))
	e.fx.Set(func(f *fakeExecutor) {
		f.Diffs[c.ID] = DiffStat{Files: 2, Added: 10, Removed: 3, Patch: "+use one store"}
	})

	clk.advance(61 * time.Minute)
	e.tick()

	s := e.starts(1)[0]
	assert.Equal(t, StepStart{Workspace: testWS, Card: c.ID, Step: "architect", Kind: "review", Size: "S", Model: "fable", Runtime: "claude"}, StepStart{
		Workspace: s.Workspace, Card: s.Card, Step: s.Step, Kind: s.Kind, Size: s.Size, Model: s.Model, Runtime: s.Runtime,
	})
	assert.Contains(t, s.Prompt, "factory_verdict {request: \""+r.ID+"\"")
	assert.Contains(t, s.Prompt, "2 files, +10 -3")
	assert.Contains(t, s.Prompt, "+use one store")
	assert.Contains(t, s.Prompt, "The user did not answer in time")

	reply, err := e.verdict(s.Run, r.ID, verdictApprove, "", "one store keeps the moves simple")
	require.NoError(t, err)
	assert.Equal(t, "dev", reply.Card.Step)
	assert.True(t, reply.Card.Marks.DecidedForYou)
	assert.Equal(t, Verdict{Kind: verdictApprove, Notes: "one store keeps the moves simple", By: "model:fable", At: clk.now(), ByFallback: true}, *reply.Request.Verdict)
	last := e.a.tl.list(testWS, c.ID, 0, 10)
	verdict := last[len(last)-2]
	assert.Equal(t, Entry{Kind: entryVerdict, By: "model:fable", Step: "architect", Text: verdictApprove, Why: "one store keeps the moves simple", ByFallback: true}, Entry{
		Kind: verdict.Kind, By: verdict.By, Step: verdict.Step, Text: verdict.Text, Why: verdict.Why, ByFallback: verdict.ByFallback,
	})
}

func TestQuestionFallbackAnswersThroughTheExecutor(t *testing.T) {
	e, clk := newClockEnv(t)
	b := e.board()
	dev, err := e.a.store.putAgent(t.Context(), testWS, Agent{
		ID: "fa_dev", Name: "Dev", Roles: []string{"Developer"}, Runtime: runtimeClaude, CardsAtOnce: 1,
		Fallbacks: map[string]Address{fallbackQuestion: "model:fable"},
	}, true)
	require.NoError(t, err)
	c := e.card(b, "dev", "Pick a store", clk.now())
	e.pull()
	run := e.starts(1)[0].Run
	e.started(c.ID)
	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: "el_1", Text: "Which database?"})
	testutil.Eventually(t, func() bool {
		q, ok := openQuestion(e.a.store.requestsOf(testWS, c.ID), run)
		return ok && q.Fallback != nil
	}, waitFor)

	clk.advance(61 * time.Minute)
	e.tick()

	s := e.starts(2)[1]
	assert.Equal(t, "fable", s.Model)
	assert.Contains(t, s.Prompt, "Which database?")
	reply, err := e.verdict(s.Run, reqOf(t, e, c.ID, 1).ID, verdictAnswer, "", "use sqlite")
	require.NoError(t, err)
	assert.Equal(t, []fakeAnswer{{Run: run, Request: "el_1", Text: "use sqlite"}}, e.fx.Answered())
	assert.Equal(t, Address("model:fable"), reply.Request.Verdict.By)
	assert.True(t, reply.Request.Verdict.ByFallback)
	now := e.cardNow(c.ID)
	assert.True(t, now.Marks.DecidedForYou)
	assert.Equal(t, stateWorking, now.State)
	assert.Equal(t, agentAddress(dev.ID), reqOf(t, e, c.ID, 1).From)
}

func reqOf(t *testing.T, e *pullEnv, card string, n int) Request {
	reqs := e.a.store.requestsOf(testWS, card)
	require.Len(t, reqs, n)
	return reqs[n-1]
}

func TestQuestionFallbackPicksTheAgentsThenTheBoards(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	_, err := a.store.putAgent(t.Context(), testWS, Agent{ID: "fa_boss", Name: "Boss"}, true)
	require.NoError(t, err)
	_, err = a.store.putAgent(t.Context(), testWS, Agent{ID: "fa_own", Name: "Own", Fallbacks: map[string]Address{fallbackQuestion: "agent:fa_boss"}}, true)
	require.NoError(t, err)
	_, err = a.store.putAgent(t.Context(), testWS, Agent{ID: "fa_plain", Name: "Plain"}, true)
	require.NoError(t, err)
	gate := a.testCard(t, b, "architect", stateWorking)
	plain := a.testCard(t, b, "dev", stateWorking)

	assert.Equal(t, &Fallback{After: time.Hour, To: "agent:fa_boss"}, a.questionFallback(testWS, gate, "agent:fa_own"))
	assert.Equal(t, &Fallback{After: time.Hour, To: "model:fable"}, a.questionFallback(testWS, gate, "agent:fa_plain"))
	assert.Equal(t, &Fallback{After: defaultFallbackAfter, To: "agent:fa_boss"}, a.questionFallback(testWS, plain, "agent:fa_own"))
	assert.Nil(t, a.questionFallback(testWS, plain, "agent:fa_plain"))
}

func TestCodexModelDeciderRunsOnCodex(t *testing.T) {
	e, clk := newClockEnv(t)
	b := e.a.testBoard(t)
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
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

func TestADeciderStartsOnceFromAnOldCopyOfTheRequest(t *testing.T) {
	e, clk := newClockEnv(t)
	c, _ := e.a.waitAtGate(t, e.a.testBoard(t))
	clk.advance(61 * time.Minute)
	e.tick()
	e.starts(1)
	old := reqOf(t, e, c.ID, 1)
	old.Started = false

	require.NoError(t, e.a.startDecider(t.Context(), testWS, old))

	assert.Len(t, e.fx.Started(), 1)
}

func TestDeciderReviseHasACap(t *testing.T) {
	e, clk := newClockEnv(t)
	b := e.a.testBoard(t)
	c := e.a.gateCard(t, b, "architecture")

	for round := 1; round <= reviseCap+1; round++ {
		_, _, err := e.a.advance(t.Context(), testWS, c.ID, "dev", architect, "")
		require.NoError(t, err)
		clk.advance(61 * time.Minute)
		e.tick()
		s := e.starts(round)[round-1]
		reply, err := e.verdict(s.Run, reqOf(t, e, c.ID, round).ID, verdictRevise, "", "more detail")
		require.NoError(t, err)
		if round <= reviseCap {
			assert.Equal(t, stateQueued, reply.Card.State)
			assert.Equal(t, round, reply.Card.Loops["architect>revise"])
		}
	}

	now := e.cardNow(c.ID)
	assert.Equal(t, stateCapReached, now.State)
	assert.Equal(t, "architect", now.Step)
	assert.Equal(t, reviseCap, now.Loops["architect>revise"])
	assert.Equal(t, Entry{Kind: entryMark, Step: "architect", Text: markCapReached}, Entry{Kind: e.lastEntry(c.ID).Kind, Step: e.lastEntry(c.ID).Step, Text: e.lastEntry(c.ID).Text})
}

func TestDeciderThatEndsWithoutAVerdictGivesTheGateToYou(t *testing.T) {
	e, clk := newClockEnv(t)
	c, r := e.a.waitAtGate(t, e.a.testBoard(t))
	clk.advance(61 * time.Minute)
	e.tick()
	s := e.starts(1)[0]

	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: s.Run})

	testutil.Eventually(t, func() bool {
		got, _ := e.a.store.request(testWS, r.ID)
		return got.To == userLocal
	}, waitFor)
	got, _ := e.a.store.request(testWS, r.ID)
	assert.Nil(t, got.Fallback)
	assert.Equal(t, stateWaitsForApproval, e.cardNow(c.ID).State)
	testutil.Eventually(t, func() bool { return e.lastEntry(c.ID).Text == markNoAnswer+whyDeciderEnded }, waitFor)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
}

func TestDeciderStartFailuresAreCountedAcrossARestart(t *testing.T) {
	e, clk := newClockEnv(t)
	c, r := e.a.waitAtGate(t, e.a.testBoard(t))
	e.fx.Set(func(f *fakeExecutor) { f.StartErr = errors.New("no slot") })
	clk.advance(61 * time.Minute)
	fails := func() int {
		got, _ := e.a.store.request(testWS, r.ID)
		return got.StartFails
	}
	for want := 1; want <= 2; want++ {
		e.tick()
		testutil.Eventually(t, func() bool { return fails() == want }, waitFor)
		clk.advance(pullTick + time.Second)
	}

	e.a.stopWork()
	e.a = newTestAppOn(t, e.kv, clk.now)
	e.a.wire(e.fx, e.host)
	t.Cleanup(e.a.stopWork)
	e.a.startLoop()
	e.tick()

	testutil.Eventually(t, func() bool {
		got, _ := e.a.store.request(testWS, r.ID)
		return got.To == userLocal
	}, waitFor)
	assert.Equal(t, stateWaitsForApproval, e.cardNow(c.ID).State)
}

func TestDeciderPromptShowsTheQuestionOfItsOwnRequest(t *testing.T) {
	in := deciderInput{
		Request: Request{Kind: requestQuestion, Ask: "Which database?"},
		Card:    Card{Number: 3, Title: "Store it", Ask: "A newer question"},
		Step:    Step{ID: "dev", Title: "Dev"},
	}

	assert.Contains(t, deciderPrompt(in), "Which database?")
	assert.NotContains(t, deciderPrompt(in), "A newer question")
}

func TestFallbackModelMissingRunsTheDefaultAndSaysSo(t *testing.T) {
	e, clk := newClockEnv(t)
	c, r := e.a.waitAtGate(t, e.a.testBoard(t))
	e.fx.Set(func(f *fakeExecutor) {
		f.Rts = []RuntimeInfo{{Name: runtimeClaude, Models: []string{"opus", "sonnet"}, Default: "opus", Usable: true}}
	})

	clk.advance(61 * time.Minute)
	e.tick()

	s := e.starts(1)[0]
	assert.Equal(t, "opus", s.Model)
	assert.Equal(t, "Fable not available · Opus is deciding", e.a.substituteLine(testWS, e.cardNow(c.ID)))
	assert.Equal(t, "Fable is deciding", e.a.fallbackOf(testWS, e.cardNow(c.ID)).Who)
	_, err := e.verdict(s.Run, r.ID, verdictApprove, "", "fine")
	require.NoError(t, err)
	assert.Equal(t, "Fable not available · Opus decided", e.a.substituteLine(testWS, e.cardNow(c.ID)))
	entries := e.a.tl.list(testWS, c.ID, 0, 20)
	assert.Equal(t, "Fable not available · Opus decided", e.a.eventRow(testWS, e.a.testBoard(t), entries[len(entries)-2]).Label)
}

func TestSubstituteThatGaveNoVerdictIsNotNamedOnTheUsersGate(t *testing.T) {
	e, clk := newClockEnv(t)
	c, _ := e.a.waitAtGate(t, e.a.testBoard(t))
	e.fx.Set(func(f *fakeExecutor) {
		f.Rts = []RuntimeInfo{{Name: runtimeClaude, Models: []string{"opus"}, Default: "opus", Usable: true}}
	})
	clk.advance(61 * time.Minute)
	e.tick()

	e.a.deciderEnded(t.Context(), ExecEvent{Workspace: testWS, Card: c.ID, Run: e.starts(1)[0].Run})

	assert.Equal(t, "Only you · Fable failed", e.a.fallbackOf(testWS, e.cardNow(c.ID)).Who)
	assert.Empty(t, e.a.substituteLine(testWS, e.cardNow(c.ID)))
}

func TestGateWithNoFallbackSaysItWaitsForTheUser(t *testing.T) {
	e, clk := newClockEnv(t)
	b := e.a.testBoard(t)
	c, _ := e.a.waitAtGate(t, b)
	e.fx.Set(func(f *fakeExecutor) {
		f.Rts = []RuntimeInfo{{Name: runtimeClaude, Usable: false, State: runtimeSignIn, Why: "not signed in"}, {Name: runtimeCodex, Models: []string{"gpt"}, Default: "gpt", Usable: true, State: runtimeReady}}
	})

	clk.advance(61 * time.Minute)
	e.tick()

	testutil.Eventually(t, func() bool {
		r, ok := e.a.waitingRequest(testWS, e.cardNow(c.ID))
		return ok && isUserAddress(r.To)
	}, waitFor)
	assert.Empty(t, e.fx.Started())
	assert.Equal(t, "Only you · Fable failed", e.a.fallbackOf(testWS, e.cardNow(c.ID)).Who)
	assert.Contains(t, e.lastEntry(c.ID).Text, "not signed in")
}

func TestFallbackRunsOnAnInstallableRuntimeAndNeverOnAnotherOne(t *testing.T) {
	e, clk := newClockEnv(t)
	c, _ := e.a.waitAtGate(t, e.a.testBoard(t))
	e.fx.Set(func(f *fakeExecutor) {
		f.Rts = []RuntimeInfo{{Name: runtimeClaude, Models: []string{"fable"}, Default: "fable", State: runtimeInstall, Why: "install · M"}, {Name: runtimeCodex, Usable: true, State: runtimeReady}}
	})

	clk.advance(61 * time.Minute)
	e.tick()

	assert.Equal(t, runtimeClaude, e.starts(1)[0].Runtime)
	assert.Empty(t, e.a.substituteLine(testWS, e.cardNow(c.ID)))
}

func TestDeciderNameSurvivesARestart(t *testing.T) {
	e, clk := newClockEnv(t)
	c, _ := e.a.waitAtGate(t, e.a.testBoard(t))
	e.fx.Set(func(f *fakeExecutor) {
		f.Rts = []RuntimeInfo{{Name: runtimeClaude, Models: []string{"opus"}, Default: "opus", Usable: true}}
	})
	clk.advance(61 * time.Minute)
	e.tick()
	e.starts(1)

	again := newTestAppOn(t, e.kv, clk.now)

	assert.Equal(t, "Fable not available · Opus is deciding", again.substituteLine(testWS, c))
}
