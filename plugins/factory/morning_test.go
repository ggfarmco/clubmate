package main

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/plugins/internal/backlogapi"
)

func newMorningApp(t *testing.T, clk *clock) (*app, *fakeHost) {
	a := newTestAppOn(t, newMemKV(), clk.now)
	host := &fakeHost{pages: map[string]string{}, dots: map[string]int{}}
	a.exec, a.host = newFakeExecutor(), host
	return a, host
}

func (a *app) away(t *testing.T, on bool) Away {
	args := awayArgs{On: &on}
	out, err := awayCommand(a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	return out.(Away)
}

func (a *app) settledByFallback(t *testing.T, c Card, at time.Time) {
	_, _, err := a.store.mutateGate(t.Context(), testWS, c.ID, func(c *Card, put func(Request) Request) error {
		put(Request{Step: "architect", Kind: requestGate, To: "model:fable", Decider: userLocal, Created: at.Add(-time.Hour), Verdict: &Verdict{Kind: verdictApprove, By: "model:fable", At: at, ByFallback: true}})
		return nil
	})
	require.NoError(t, err)
}

func TestMorningNamesTheModelThatRanInPlaceOfTheUnavailableOne(t *testing.T) {
	clk := newClock()
	a, _ := newMorningApp(t, clk)
	b := a.testBoard(t)
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "settled", Step: "dev", State: stateQueued, Since: clk.at, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	at := clk.at.Add(time.Hour)
	_, _, err = a.store.mutateGate(t.Context(), testWS, c.ID, func(c *Card, put func(Request) Request) error {
		put(Request{Step: "architect", Kind: requestGate, To: "model:fable", Decider: userLocal, Created: clk.at, Verdict: &Verdict{Kind: verdictApprove, By: "model:fable", At: at, ByFallback: true, Ran: "opus"}})
		return nil
	})
	require.NoError(t, err)
	clk.at = at.Add(time.Hour)

	m := a.morning(testWS)

	require.Len(t, m.Settled, 1)
	assert.Equal(t, "Fable not available · Opus approved the architect gate", m.Settled[0].Text)
}

func (a *app) landedCard(t *testing.T, b Board, title string, at time.Time) Card {
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: title, Step: "done", State: stateDone, Requester: userLocal, BroughtBy: userLocal, Landing: &Landing{Gateless: true, Commit: "abc123def4567", At: at}})
	require.NoError(t, err)
	return c
}

func TestAwayStartsFallbacksNow(t *testing.T) {
	clk := newClock()
	a, _ := newMorningApp(t, clk)
	_, waiting := a.waitAtGate(t, a.testBoard(t))
	require.Equal(t, userLocal, waiting.To)

	got := a.away(t, true)

	assert.True(t, got.On)
	moved, ok := a.store.request(testWS, waiting.ID)
	require.True(t, ok)
	assert.Equal(t, Address("model:fable"), moved.To)
	assert.Nil(t, moved.Deadline)
}

func TestAwayOffPostsOneWhileYouWereAwayRow(t *testing.T) {
	clk := newClock()
	a, host := newMorningApp(t, clk)
	b := a.testBoard(t)

	a.away(t, true)
	clk.at = clk.at.Add(time.Hour)
	a.away(t, false)
	assert.Empty(t, host.posted())

	a.away(t, true)
	started := clk.at
	settled := a.gateCard(t, b)
	a.settledByFallback(t, settled, started.Add(time.Hour))
	a.landedCard(t, b, "landed alone", started.Add(2*time.Hour))
	clk.at = started.Add(3 * time.Hour)
	a.away(t, false)

	posts := host.posted()
	require.Len(t, posts, 1)
	assert.Equal(t, "notify.post", posts[0].Method)
	assert.Equal(t, contract.Notification{WorkspaceID: testWS, Title: "Factory", Message: "While you were away: 1 settled, 1 landed", Kind: "info", Open: &contract.NotificationOpen{Section: "factory", Page: "morning"}}, posts[0].Params)
	require.NoError(t, a.landPass(t.Context(), testWS))
	a.away(t, false)
	assert.Len(t, host.posted(), 1)
	assert.Empty(t, a.store.awayOf(testWS).Pending)
}

func TestAwaySurvivesARestart(t *testing.T) {
	clk := newClock()
	kv := newMemKV()
	first := newTestAppOn(t, kv, clk.now)
	first.exec, first.host = newFakeExecutor(), &fakeHost{}
	first.away(t, true)

	again := newTestAppOn(t, kv, clk.now)

	got := again.store.awayOf(testWS)
	assert.True(t, got.On)
	assert.True(t, got.Since.Equal(clk.at))
	again.exec = newFakeExecutor()
	require.NotNil(t, again.morning(testWS).Away)
}

func TestMorningListGroups(t *testing.T) {
	clk := newClock()
	a, _ := newMorningApp(t, clk)
	b := a.testBoard(t)
	start := clk.at
	add := func(title, state string, since time.Time, fn func(*Card)) Card {
		c := Card{Board: b.ID, Title: title, Step: "qa", State: state, Since: since, Requester: userLocal, BroughtBy: userLocal}
		if fn != nil {
			fn(&c)
		}
		stored, err := a.store.addCard(t.Context(), testWS, c)
		require.NoError(t, err)
		return stored
	}
	newer := add("asks later", stateAsksYou, start.Add(2*time.Hour), func(c *Card) { c.Ask = "which one?" })
	older := add("asks first", stateAsksYou, start.Add(time.Hour), func(c *Card) { c.Ask = "which one?" })
	blocked := add("blocked one", stateBlocked, start.Add(time.Hour), func(c *Card) { c.Why = "checks failed twice" })
	capped := add("capped one", stateCapReached, start.Add(time.Hour), nil)
	settled := add("settled one", stateQueued, start.Add(time.Hour), nil)
	a.settledByFallback(t, settled, start.Add(3*time.Hour))
	landed := a.landedCard(t, b, "landed one", start.Add(4*time.Hour))
	_, err := a.store.mutateAway(t.Context(), testWS, func(v *Away) error {
		*v = Away{Since: start, Until: start.Add(8 * time.Hour)}
		return nil
	})
	require.NoError(t, err)
	clk.at = start.Add(9 * time.Hour)

	m := a.morning(testWS)

	ids := func(lines []CardLine) []string {
		out := []string{}
		for _, l := range lines {
			out = append(out, l.Card)
		}
		return out
	}
	assert.Equal(t, []string{older.ID, newer.ID}, ids(m.WaitsForYou))
	assert.ElementsMatch(t, []string{blocked.ID, capped.ID}, ids(m.Broken))
	assert.Equal(t, []string{settled.ID}, ids(m.Settled))
	assert.Equal(t, "Fable (model) approved the architect gate", m.Settled[0].Text)
	assert.Equal(t, []string{landed.ID}, ids(m.Landed))
	assert.Equal(t, "abc123def4567", m.Landed[0].Commit)
	assert.Equal(t, &Span{Since: start, Until: start.Add(8 * time.Hour)}, m.Away)
}

func TestUsageLimitHoldsFallbacksAndPullThenGoesOn(t *testing.T) {
	e := newPullEnv(t)
	until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &until} })
	b := e.board()
	e.developer("Dev")
	held := e.card(b, "dev", "held by the limit", time.Now())
	gated := e.card(b, "architect", "gate due", time.Now())
	past := time.Now().Add(-time.Minute)
	_, _, err := e.a.store.mutateGate(t.Context(), testWS, gated.ID, func(c *Card, put func(Request) Request) error {
		c.State = stateWaitsForApproval
		put(Request{Step: "architect", Kind: requestGate, To: userLocal, Decider: userLocal, Created: past.Add(-time.Hour), Deadline: &past, Fallback: &Fallback{After: time.Hour, To: "model:fable"}})
		return nil
	})
	require.NoError(t, err)

	e.pull()
	e.a.settleDue(t.Context(), testWS, nil)

	testutil.Never(t, func() bool { return len(e.fx.Started()) > 0 }, quietTime)
	got := e.cardNow(held.ID)
	assert.Equal(t, stateWaitsForLimit, got.State)
	require.NotNil(t, got.LimitBack)
	assert.True(t, until.Equal(*got.LimitBack))
	req := e.a.store.requestsOf(testWS, gated.ID)[0]
	assert.Equal(t, userLocal, req.To)
	assert.True(t, req.WaitsForLimit)
	assert.True(t, until.Equal(*req.LimitBack))
	m := e.a.morning(testWS)
	assert.Empty(t, m.Broken)
	for _, n := range e.a.needList(testWS) {
		assert.NotEqual(t, held.ID, n.ID)
	}
	require.Len(t, m.LimitStood, 1)
	assert.Equal(t, runtimeClaude, m.LimitStood[0].Runtime)
	assert.Equal(t, 2, m.LimitStood[0].Count)

	e.fx.Set(func(f *fakeExecutor) { f.Caps = map[string]CapacityState{} })
	e.fx.Push(ExecEvent{Kind: execLimitOver, Workspace: testWS, Card: held.ID, Run: "fs_x"})
	testutil.Eventually(t, func() bool {
		return slices.ContainsFunc(e.fx.Started(), func(s StepStart) bool { return s.Card == held.ID })
	}, waitFor)
	e.a.settleDue(t.Context(), testWS, nil)

	assert.Equal(t, stateWorking, e.cardNow(held.ID).State)
	assert.Equal(t, Address("model:fable"), e.a.store.requestsOf(testWS, gated.ID)[0].To)
	e.restart()
	again := e.a.morning(testWS).LimitStood
	require.Len(t, again, 1)
	assert.Equal(t, 2, again[0].Count)
	assert.False(t, again[0].To.IsZero())
}

func TestBrokenActions(t *testing.T) {
	tests := []struct {
		name  string
		act   string
		state string
		setup func(*Card)
		check func(t *testing.T, a *app, host *fakeHost, c Card)
	}{
		{"more rounds", actMoreRounds, stateCapReached, func(c *Card) { c.Loops = map[string]int{"qa>dev": 3} }, func(t *testing.T, _ *app, _ *fakeHost, c Card) {
			assert.Equal(t, stateQueued, c.State)
			assert.Equal(t, 2, c.Loops["qa>dev"])
		}},
		{"by hand", actByHand, stateBlocked, func(c *Card) { c.Why = "checks failed twice" }, func(t *testing.T, a *app, _ *fakeHost, c Card) {
			assert.Equal(t, stateAsksYou, c.State)
			assert.Equal(t, columnNeedsYou, a.withColumn(testWS, c).Column)
			assert.Equal(t, askByHand, a.needList(testWS)[0].Text[len(onTheMac):])
		}},
		{"to the analyst", actToAnalyst, stateBlocked, nil, func(t *testing.T, _ *app, _ *fakeHost, c Card) {
			assert.Equal(t, "analyst", c.Step)
			assert.Equal(t, stateQueued, c.State)
		}},
		{"won't do", actWontDo, stateBlocked, func(c *Card) { c.Backlog = 5 }, func(t *testing.T, a *app, host *fakeHost, c Card) {
			assert.Equal(t, stateWontDo, c.State)
			assert.Equal(t, columnArchive, a.withColumn(testWS, c).Column)
			done := published(a, topicCardDone)
			require.Len(t, done, 1)
			assert.Contains(t, string(done[0]), `"wontDo":true`)
			b, _ := a.store.board(testWS, c.Board)
			assert.Equal(t, backlogapi.WhyWontDo, a.backlogCard(testWS, b, c).Ended)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, host := newMorningApp(t, newClock())
			c := a.testCard(t, a.testBoard(t), "qa", tt.state)
			if tt.setup != nil {
				var err error
				c, err = a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
					tt.setup(c)
					return nil
				})
				require.NoError(t, err)
			}
			args := brokenArgs{Card: c.ID, Act: tt.act}
			_, err := brokenCommand(a, t.Context(), agentCmd(args), args)
			require.ErrorIs(t, err, errUserOnlyBroken)

			_, err = brokenCommand(a, t.Context(), userCmd(args), args)

			require.NoError(t, err)
			got, _ := a.store.card(testWS, c.ID)
			tt.check(t, a, host, got)
		})
	}
}

func TestBrokenActionsRefuseACardThatIsNotBroken(t *testing.T) {
	a, _ := newMorningApp(t, newClock())
	c := a.testCard(t, a.testBoard(t), "qa", stateWorking)
	args := brokenArgs{Card: c.ID, Act: actWontDo}

	_, err := brokenCommand(a, t.Context(), userCmd(args), args)

	assert.ErrorIs(t, err, errNotBroken)
	got, _ := a.store.card(testWS, c.ID)
	assert.Equal(t, stateWorking, got.State)
}
