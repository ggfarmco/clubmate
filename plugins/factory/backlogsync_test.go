package main

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

func (e *pullEnv) syncs() []backlogapi.SyncArgs {
	var out []backlogapi.SyncArgs
	for _, c := range e.host.sentTo(cmdid.BacklogBoardSync) {
		out = append(out, c.Args.(backlogapi.SyncArgs))
	}
	return out
}

func (e *pullEnv) synced(match func(backlogapi.Card) bool) backlogapi.Card {
	e.t.Helper()
	var found backlogapi.Card
	testutil.Eventually(e.t, func() bool {
		for _, s := range e.syncs() {
			for _, c := range s.Cards {
				if match(c) {
					found = c
					return true
				}
			}
		}
		return false
	}, waitFor)
	return found
}

func (e *pullEnv) taskCard(step string) Card {
	e.t.Helper()
	b := e.board0()
	c, err := e.a.store.addCard(e.t.Context(), testWS, Card{Board: b.ID, Title: "Ship", Step: step, State: stateQueued, Backlog: 12, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(e.t, err)
	return c
}

func (h *fakeHost) set(fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn()
}

func (e *pullEnv) backlogReady() {
	e.a.busEvent(e.t.Context(), nil, "", pluginsdk.Event{Topic: backlogapi.TopicReady, Source: backlogSource})
}

func (e *pullEnv) end(card Card, why string) {
	e.t.Helper()
	args := backlogapi.End{Card: card.ID, Why: why, At: time.Now()}
	cmd := userCmd(args)
	cmd.Via = viaBacklog
	_, err := cardEndCommand(e.a, e.t.Context(), cmd, args)
	require.NoError(e.t, err)
}

func TestBacklogSyncOnChange(t *testing.T) {
	e := newPullEnv(t)
	c := e.taskCard("dev")
	e.a.sendBacklog(t.Context(), testWS)
	require.NotEmpty(t, e.syncs())
	first := e.syncs()[len(e.syncs())-1]
	require.Len(t, first.Cards, 1)
	assert.Equal(t, "Developer · queued", first.Cards[0].State)

	before := len(e.syncs())
	e.a.sendBacklog(t.Context(), testWS)
	assert.Len(t, e.syncs(), before, "the same list is not sent twice")

	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.State, c.Ask = stateAsksYou, "Which one?"
		return nil
	})
	require.NoError(t, err)
	e.a.sendBacklog(t.Context(), testWS)
	last := e.syncs()[len(e.syncs())-1]
	assert.Greater(t, last.Seq, first.Seq)
	assert.True(t, last.Cards[0].NeedsYou)

	before = len(e.syncs())
	e.backlogReady()
	testutil.Eventually(t, func() bool { return len(e.syncs()) > before }, waitFor)
}

func TestSyncSaysThatTheBoardIsOff(t *testing.T) {
	e := newPullEnv(t)
	e.taskCard("dev")
	_, err := e.a.store.mutateBoard(t.Context(), testWS, e.board0().ID, func(b *Board) error {
		b.Live = false
		return nil
	})
	require.NoError(t, err)
	e.a.sendBacklog(t.Context(), testWS)
	last := e.syncs()[len(e.syncs())-1]
	assert.Equal(t, "Developer · the board is off", last.Cards[0].State)
	assert.Contains(t, last.Boards[0].FirstStep, "the board is off")
}

func TestNoSyncForAnUnreadWorkspace(t *testing.T) {
	e := newPullEnv(t)

	e.a.sendBacklog(t.Context(), "w-not-read")

	assert.Empty(t, e.syncs())
}

func TestEndStopsEveryRun(t *testing.T) {
	e := newPullEnv(t)
	e.board()
	e.developer("Dev")
	c := e.taskCard("dev")
	e.a.poke(testWS)
	run := e.started(c.ID).Run
	require.NoError(t, e.a.rememberRun(t.Context(), testWS, c.ID, pastRun{Run: "fs_plan", Step: "plan", Agent: devAgent}))
	_, _, err := e.a.store.mutateGate(t.Context(), testWS, c.ID, func(_ *Card, put func(Request) Request) error {
		put(Request{Step: "dev", Kind: requestGate, To: devAgent, Run: "fs_decider"})
		return nil
	})
	require.NoError(t, err)

	e.end(c, backlogapi.WhyReturned)

	testutil.Eventually(t, func() bool { got := e.cardNow(c.ID).Ended; return got != nil && got.Stopped }, waitFor)
	assert.Subset(t, e.fx.Stopped(), []string{run, "fs_plan", "fs_decider"})
	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: run})
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
	got := e.cardNow(c.ID)
	assert.Equal(t, stateWontDo, got.State)
	assert.NotNil(t, e.a.store.requestsOf(testWS, c.ID)[0].Verdict)
	text, _ := e.a.stateLine(e.board0(), got)
	assert.Equal(t, "Returned to the backlog", text)
}

func TestEndSurvivesARestart(t *testing.T) {
	e := newPullEnv(t)
	c := e.taskCard("dev")
	require.NoError(t, e.a.rememberRun(t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: devAgent}))
	e.fx.Set(func(f *fakeExecutor) { f.StopErr = errors.New("agents is down") })
	e.end(c, backlogapi.WhyReturned)
	testutil.Eventually(t, func() bool { return len(e.fx.Stopped()) > 0 }, waitFor)
	assert.False(t, e.cardNow(c.ID).Ended.Stopped)

	e.fx.Set(func(f *fakeExecutor) { f.StopErr, f.Stops = nil, nil })
	e.restart()

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).Ended.Stopped }, waitFor)
	assert.Equal(t, []string{"fs_dev"}, e.fx.Stopped())
}

func TestEndDuringAStart(t *testing.T) {
	e := newPullEnv(t)
	c := e.taskCard("dev")
	require.NoError(t, e.a.rememberRun(t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: devAgent}))
	e.a.pl.mu.Lock()
	e.a.pl.starting["fs_dev"] = true
	e.a.pl.mu.Unlock()
	e.end(c, backlogapi.WhyReturned)
	testutil.Eventually(t, func() bool { return len(e.fx.Stopped()) > 0 }, waitFor)
	before := len(e.fx.Stopped())

	e.a.pl.mu.Lock()
	delete(e.a.pl.starting, "fs_dev")
	e.a.pl.mu.Unlock()
	e.a.poke(testWS)

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).Ended.Stopped }, waitFor)
	assert.Greater(t, len(e.fx.Stopped()), before, "the session that started late is stopped too")
}

func TestWontDoReachesTheTaskAfterAFailedSync(t *testing.T) {
	e := newPullEnv(t)
	c := e.taskCard("dev")
	e.host.set(func() { e.host.fails = map[string]error{cmdid.BacklogBoardSync: errors.New("backlog is down")} })
	yes := true
	args := cardSetArgs{Card: c.ID, WontDo: &yes}
	_, err := cardSetCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	e.a.poke(testWS)
	testutil.Eventually(t, func() bool { return len(e.syncs()) > 0 }, waitFor)

	e.host.set(func() {
		e.host.fails = nil
		e.host.replies = map[string]any{cmdid.BacklogBoardSync: backlogapi.SyncReply{Settled: []string{c.ID}}}
	})
	e.restart()

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).Settled }, waitFor)
	assert.Equal(t, backlogapi.WhyWontDo, e.synced(func(c backlogapi.Card) bool { return c.Ended != "" }).Ended)
	assert.Empty(t, e.a.backlogCards(testWS))
}

func TestLandedAfterReturn(t *testing.T) {
	e := newPullEnv(t)
	c := e.mergeCard("Ship", func(c *Card) {
		c.Backlog, c.State = 12, stateWorking
		c.Landing = &Landing{Go: true, Asked: true}
	})
	e.end(c, backlogapi.WhyReturned)

	e.fx.Push(ExecEvent{Kind: execLanded, Workspace: testWS, Card: c.ID, Run: "fs_dev", Commit: "abc123def4567890"})

	sent := e.synced(func(c backlogapi.Card) bool { return c.Commit != "" })
	assert.Equal(t, backlogapi.WhyReturned, sent.Ended)
	assert.Equal(t, stateWontDo, e.cardNow(c.ID).State)
	assert.Empty(t, e.a.store.retroList(testWS))
}

func TestBringBack(t *testing.T) {
	no := false
	for _, tt := range []struct {
		name string
		why  string
		task map[string]any
		want string
	}{
		{"returned", backlogapi.WhyReturned, map[string]any{"status": "todo"}, ""},
		{"done, then moved to Todo", backlogapi.WhyDone, map[string]any{"status": "todo"}, ""},
		{"still done", backlogapi.WhyDone, map[string]any{"status": "done"}, "is closed: move it to Todo first"},
		{"an agent has it", backlogapi.WhyReturned, map[string]any{"status": "in_progress", "claimedBy": "agt_7"}, "is in progress by agt_7"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newPullEnv(t)
			c := e.taskCard("dev")
			ended := time.Now()
			e.end(c, tt.why)
			e.host.set(func() { e.host.replies = map[string]any{cmdid.BacklogGet: tt.task} })
			args := cardSetArgs{Card: c.ID, WontDo: &no}

			_, err := cardSetCommand(e.a, t.Context(), userCmd(args), args)

			if tt.want != "" {
				assert.ErrorContains(t, err, tt.want)
				return
			}
			require.NoError(t, err)
			got := e.cardNow(c.ID)
			assert.Equal(t, stateQueued, got.State)
			assert.Equal(t, "dev", got.Step)
			require.NoError(t, e.a.endCard(t.Context(), testWS, c.ID, Ended{Why: tt.why, At: ended}, ""))
			assert.Equal(t, stateQueued, e.cardNow(c.ID).State, "an end from before the bring back changes nothing")
		})
	}
}

func TestOnlyTheBacklogEndsACard(t *testing.T) {
	e := newPullEnv(t)
	c := e.taskCard("dev")
	args := backlogapi.End{Card: c.ID, Why: backlogapi.WhyReturned}
	fromAgent := agentCmd(args)
	fromAgent.Via = viaBacklog
	for _, cmd := range []pluginsdk.CommandRun{userCmd(args), fromAgent} {
		_, err := cardEndCommand(e.a, t.Context(), cmd, args)
		assert.ErrorIs(t, err, errOnlyBacklog)
	}
}
