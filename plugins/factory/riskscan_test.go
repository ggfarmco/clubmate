package main

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const keychainFile = "plugins/secrets/keychain.go"

func newStillEnv(t *testing.T) (*pullEnv, *syncClock) {
	e, clk := newClockEnv(t)
	e.a.stopWork()
	return e, clk
}

func (e *pullEnv) setRisk(b Board, rules []RiskRule) {
	_, err := e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, func(b *Board) error {
		b.Risk = rules
		return nil
	})
	require.NoError(e.t, err)
}

func (e *pullEnv) setFallback(b Board, f *Fallback) {
	_, err := e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, func(b *Board) error {
		for i := range b.Steps {
			if b.Steps[i].ID == "merge" {
				b.Steps[i].Gate.Fallback = f
			}
		}
		return nil
	})
	require.NoError(e.t, err)
}

func (f *fakeExecutor) changes(card, tip string, files ...string) {
	f.Set(func(f *fakeExecutor) {
		if f.Tips == nil {
			f.Tips, f.Files = map[string]string{}, map[string][]string{}
		}
		f.Tips[card], f.Files[card] = tip, files
	})
}

func (f *fakeExecutor) changedFails(err error) {
	f.Set(func(f *fakeExecutor) { f.ChangedErr = err })
}

func (e *pullEnv) goAway() {
	args := awayArgs{}
	_, err := awayCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
}

func (e *pullEnv) toOf(card string) Address {
	for _, r := range slices.Backward(e.openRequests(card)) {
		return r.To
	}
	return ""
}

func TestEmptyListMovesByDeadlineAndByAway(t *testing.T) {
	for name, leave := range map[string]func(*pullEnv, *syncClock){
		"deadline": func(e *pullEnv, clk *syncClock) { clk.advance(61 * time.Minute); e.tick() },
		"away":     func(e *pullEnv, _ *syncClock) { e.goAway() },
	} {
		t.Run(name, func(t *testing.T) {
			e, clk := newStillEnv(t)
			c := e.toMerge(e.mergeGate(time.Hour, opusModel), "Ship")

			leave(e, clk)

			assert.Equal(t, opusModel, e.toOf(c.ID))
			assert.Zero(t, e.fx.changedCalls())
		})
	}
}

func TestLabelHoldsGateAndQuestion(t *testing.T) {
	leave := map[string]func(*pullEnv, *syncClock){
		"deadline": func(_ *pullEnv, clk *syncClock) { clk.advance(3 * time.Hour) },
		"away":     func(e *pullEnv, _ *syncClock) { e.goAway() },
	}
	for name, walk := range leave {
		for _, question := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				e, clk := newStillEnv(t)
				b := e.mergeGate(time.Hour, opusModel)
				e.setRisk(b, secretsRule)
				_, err := e.a.store.putAgent(t.Context(), testWS, Agent{ID: "fa_dev", Name: "Dev", Roles: []string{"Developer"}, CardsAtOnce: 1, Fallbacks: map[string]Address{fallbackQuestion: "model:fable"}}, true)
				require.NoError(t, err)
				c := e.toMerge(b, "Ship")
				if question {
					_, err := e.a.answer(t, c.ID, verdictApprove, "", "")
					require.NoError(t, err)
					e.landNow()
					require.NoError(t, e.a.asks(t.Context(), ExecEvent{Workspace: testWS, Card: c.ID, Run: "fs_dev", Request: "q1", Text: "Drop the old keys?"}))
					require.Equal(t, Address("model:fable"), e.openRequests(c.ID)[0].Fallback.To)
				}
				e.fx.changes(c.ID, "tip1", "docs/a.md", keychainFile)

				walk(e, clk)
				e.tick()
				e.tick()

				assert.Equal(t, userLocal, e.toOf(c.ID))
				assert.Equal(t, []RiskMark{{Label: "secrets", Path: keychainFile}}, e.cardNow(c.ID).Risk.Marks)
			})
		}
	}
}

func TestUnreadFilesHold(t *testing.T) {
	for name, stale := range map[string]func(e *pullEnv, b Board, card string){
		"the read fails": func(e *pullEnv, _ Board, _ string) { e.fx.changedFails(errWorktreeGone); e.tick() },
		"a new commit after the scan": func(e *pullEnv, _ Board, card string) {
			e.a.settleDue(e.t.Context(), testWS, map[string]string{card: "tip2"})
		},
		"another list after the scan": func(e *pullEnv, b Board, card string) {
			e.setRisk(b, []RiskRule{{Path: "docs/", Label: "docs"}})
			e.a.settleDue(e.t.Context(), testWS, map[string]string{card: "tip1"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, clk := newStillEnv(t)
			b := e.mergeGate(time.Hour, opusModel)
			e.setRisk(b, secretsRule)
			c := e.toMerge(b, "Ship")
			e.fx.changes(c.ID, "tip1", "main.go")
			e.tick()
			require.Equal(t, holdNone, holdOf(Board{Risk: secretsRule}, e.cardNow(c.ID)).Kind)
			clk.advance(3 * time.Hour)

			stale(e, b, c.ID)

			assert.Equal(t, userLocal, e.toOf(c.ID))
			e.fx.changedFails(nil)
			e.tick()
			assert.Equal(t, opusModel, e.toOf(c.ID))
		})
	}
}

func TestAnEmptiedListHoldsNothing(t *testing.T) {
	e, clk := newStillEnv(t)
	b := e.mergeGate(time.Hour, opusModel)
	e.setRisk(b, secretsRule)
	late, away := e.toMerge(b, "Late"), e.toMerge(b, "Away")
	e.fx.changes(late.ID, "tip1", keychainFile)
	e.fx.changes(away.ID, "tip1", keychainFile)
	e.tick()
	require.NotNil(t, e.cardNow(late.ID).Risk)

	e.setRisk(b, nil)
	calls := e.fx.changedCalls()
	clk.advance(30 * time.Minute)
	e.tick()
	require.Equal(t, userLocal, e.toOf(late.ID))
	clk.advance(31 * time.Minute)
	e.tick()

	assert.Equal(t, opusModel, e.toOf(late.ID))
	assert.Equal(t, opusModel, e.toOf(away.ID))
	assert.Equal(t, calls, e.fx.changedCalls())
}

func TestScanHasOneDeadline(t *testing.T) {
	e, clk := newStillEnv(t)
	e.a.riskWait = 50 * time.Millisecond
	b := e.mergeGate(time.Hour, opusModel)
	e.setRisk(b, secretsRule)
	first, second := e.toMerge(b, "First"), e.toMerge(b, "Second")
	e.fx.Set(func(f *fakeExecutor) { f.ChangedHang = map[string]bool{first.ID: true} })
	clk.advance(2 * time.Hour)

	e.a.settleDue(t.Context(), testWS, e.a.scanRisk(t.Context(), testWS))

	assert.Equal(t, unreadSlow, e.cardNow(first.ID).Risk.Err)
	assert.Nil(t, e.cardNow(second.ID).Risk)
	assert.Equal(t, userLocal, e.toOf(second.ID))

	e.a.settleDue(t.Context(), testWS, e.a.scanRisk(t.Context(), testWS))
	assert.Equal(t, opusModel, e.toOf(second.ID))
	assert.Equal(t, userLocal, e.toOf(first.ID))
}

func TestAwayWithAListMovesOnThePoke(t *testing.T) {
	e, _ := newClockEnv(t)
	b := e.mergeGate(time.Hour, opusModel)
	e.setRisk(b, secretsRule)
	c := e.toMerge(b, "Ship")
	e.fx.changes(c.ID, "tip1", "main.go")

	e.goAway()

	testutil.Eventually(t, func() bool { return e.toOf(c.ID) == opusModel }, waitFor)
}

func TestRefit(t *testing.T) {
	opus, fable := &Fallback{After: time.Hour, To: opusModel}, Address("model:fable")
	at := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	in := func(d time.Duration) *time.Time { u := at.Add(d); return &u }
	for _, tt := range []struct {
		name string
		was  Request
		gate *Fallback
		want Request
	}{
		{"a new time", Request{Fallback: opus, Deadline: in(5 * time.Minute)}, &Fallback{After: 2 * time.Hour, To: opusModel}, Request{Fallback: &Fallback{After: 2 * time.Hour, To: opusModel}, Deadline: in(2 * time.Hour)}},
		{"a new decider", Request{Fallback: opus, Deadline: in(5 * time.Minute), WaitsForLimit: true, LimitBack: in(0)}, &Fallback{After: time.Hour, To: fable}, Request{Fallback: &Fallback{After: time.Hour, To: fable}, Deadline: in(time.Hour)}},
		{"nobody any more", Request{Fallback: opus, Deadline: in(5 * time.Minute)}, nil, Request{}},
		{"somebody after nobody", Request{}, opus, Request{Fallback: opus, Deadline: in(time.Hour)}},
		{"paused", Request{Fallback: opus, Paused: true, PausedLeft: time.Minute}, &Fallback{After: 2 * time.Hour, To: opusModel}, Request{Fallback: &Fallback{After: 2 * time.Hour, To: opusModel}, Paused: true, PausedLeft: 2 * time.Hour}},
		{"taken back", Request{NoFallback: noFallbackTakenBack}, opus, Request{NoFallback: noFallbackTakenBack}},
		{"the same values", Request{Fallback: opus, Deadline: in(5 * time.Minute)}, &Fallback{After: time.Hour, To: opusModel}, Request{Fallback: opus, Deadline: in(5 * time.Minute)}},
	} {
		tt.was.Kind, tt.was.To = requestGate, userLocal
		tt.want.Kind, tt.want.To = requestGate, userLocal
		refit(&tt.was, Gate{Fallback: tt.gate}, at)
		assert.Equal(t, tt.want, tt.was, tt.name)
	}
}

func TestRefittedTargetAtItsLimitWaits(t *testing.T) {
	e, clk := newStillEnv(t)
	b := e.mergeGate(time.Hour, "")
	c := e.toMerge(b, "Ship")
	back := clk.now().Add(5 * time.Hour)
	e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &back} })
	e.goAway()
	e.setFallback(b, &Fallback{After: time.Hour, To: opusModel})

	e.tick()

	open := e.openRequests(c.ID)[0]
	assert.Equal(t, userLocal, open.To)
	assert.True(t, open.WaitsForLimit)
	require.Len(t, e.a.store.stoods(testWS), 1)
	assert.True(t, e.a.store.stoods(testWS)[0].To.IsZero())

	e.setRisk(b, secretsRule)
	e.fx.changes(c.ID, "tip1", keychainFile)
	e.tick()
	assert.False(t, e.openRequests(c.ID)[0].WaitsForLimit)
	assert.False(t, e.a.store.stoods(testWS)[0].To.IsZero())

	e.setRisk(b, nil)
	e.tick()
	require.True(t, e.openRequests(c.ID)[0].WaitsForLimit)
	e.setFallback(b, nil)
	e.tick()
	assert.False(t, e.openRequests(c.ID)[0].WaitsForLimit)
}

func (e *pullEnv) approvedByFallback(rules []RiskRule) Card {
	b := e.mergeGate(time.Hour, opusModel)
	c := e.toMerge(b, "Ship")
	e.fallbackSays(c, verdictApprove, "")
	e.setRisk(b, rules)
	return c
}

func TestMayLandHoldsANewLabel(t *testing.T) {
	e, _ := newStillEnv(t)
	c := e.approvedByFallback(secretsRule)

	got := e.mayLand(mayLandArgs{Card: c.ID, Into: "main", Files: []string{keychainFile}})

	assert.False(t, got.OK)
	assert.Contains(t, got.Text, "secrets · "+keychainFile)
	require.Len(t, e.openRequests(c.ID), 1)
	assert.Equal(t, userLocal, e.toOf(c.ID))
	old, _ := e.a.lastByFallback(testWS, c.ID, func(Request) bool { return true })
	assert.True(t, old.Read)
	_, err := e.giveBack(c.ID)
	require.ErrorIs(t, err, errNothingToGiveBack)

	_, err = e.a.answer(t, c.ID, verdictApprove, "", "")
	require.NoError(t, err)
	assert.True(t, e.mayLand(mayLandArgs{Card: c.ID, Into: "main", Files: []string{keychainFile}}).OK)
}

func TestMayLandWithUnreadFiles(t *testing.T) {
	unread := func(c Card) mayLandArgs { return mayLandArgs{Card: c.ID, Into: "main", Unread: true} }
	t.Run("an empty list", func(t *testing.T) {
		e, _ := newStillEnv(t)
		c := e.approvedByFallback(nil)
		assert.True(t, e.mayLand(unread(c)).OK)
		assert.Empty(t, e.openRequests(c.ID))
	})
	t.Run("a failure that lasts a minute", func(t *testing.T) {
		e, clk := newStillEnv(t)
		c := e.approvedByFallback(secretsRule)
		first := e.mayLand(unread(c))
		assert.False(t, first.OK)
		assert.Contains(t, first.Text, "Call git_land again in this turn")
		assert.True(t, e.cardNow(c.ID).Landing.Go)
		clk.advance(30 * time.Second)
		require.True(t, e.mayLand(mayLandArgs{Card: c.ID, Into: "main", Files: []string{"main.go"}}).OK)
		clk.advance(2 * time.Hour)
		assert.False(t, e.mayLand(unread(c)).OK)
		assert.Empty(t, e.openRequests(c.ID), "a good read was between the two failures")

		clk.advance(time.Minute)
		assert.False(t, e.mayLand(unread(c)).OK)
		assert.Len(t, e.openRequests(c.ID), 1)
		assert.Nil(t, e.cardNow(c.ID).Landing)
	})
	t.Run("a stored label", func(t *testing.T) {
		e, _ := newStillEnv(t)
		c := e.approvedByFallback(secretsRule)
		_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
			c.Risk = &CardRisk{Rules: rulesHash(secretsRule), Marks: []RiskMark{{Label: "secrets", Path: keychainFile}}}
			return nil
		})
		require.NoError(t, err)
		assert.False(t, e.mayLand(unread(c)).OK)
		assert.Len(t, e.openRequests(c.ID), 1)
	})
}

func (e *pullEnv) gatelessCard(files ...string) Card {
	b := e.finalGate(Gate{})
	e.setRisk(b, secretsRule)
	c, err := e.a.store.addCard(e.t.Context(), testWS, Card{Board: b.ID, Title: "Ship", Step: "security", State: stateBlocked, Branch: "factory/1-ship", Requester: userLocal, BroughtBy: userLocal})
	require.NoError(e.t, err)
	e.fx.changes(c.ID, "tip1", files...)
	require.NoError(e.t, e.a.rememberRun(e.t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: devAgent}))
	_, _, err = e.a.advance(e.t.Context(), testWS, c.ID, "merge", devAgent, "")
	require.NoError(e.t, err)
	return c
}

func TestGatelessCardWithALabelWaits(t *testing.T) {
	e, _ := newStillEnv(t)
	c := e.gatelessCard(keychainFile)

	e.landNow()

	assert.Empty(t, e.fx.landed())
	assert.Equal(t, stateWaitsForApproval, e.cardNow(c.ID).State)
	require.Len(t, e.openRequests(c.ID), 1)
	assert.Equal(t, "waits only for you: secrets · "+keychainFile, e.lastEntry(c.ID).Text)
	_, err := e.a.answer(t, c.ID, verdictApprove, "", "")
	require.NoError(t, err)
	e.landNow()
	assert.Equal(t, []string{"fs_dev>main"}, e.fx.landed())
}

func TestGatelessCardTriesAnUnreadAgain(t *testing.T) {
	e, clk := newStillEnv(t)
	e.fx.changedFails(errReadSlow)
	c := e.gatelessCard("main.go")
	try := func() {
		clk.advance(pullTick)
		e.landNow()
	}

	try()
	assert.Empty(t, e.openRequests(c.ID))
	assert.Empty(t, e.fx.landed())
	assert.False(t, e.cardNow(c.ID).Landing.UnreadAt.IsZero())
	calls := e.fx.changedCalls()
	e.landNow()
	assert.Equal(t, calls, e.fx.changedCalls(), "a burst of events reads git once in 30 s")

	try()
	e.a = newTestAppOn(t, e.kv, clk.now)
	e.a.wire(e.fx, e.host)
	t.Cleanup(e.a.stopWork)
	try()
	assert.Len(t, e.openRequests(c.ID), 1)
	assert.Empty(t, e.fx.landed())
}

func TestGatelessCardLandsAfterOneUnread(t *testing.T) {
	e, clk := newStillEnv(t)
	e.fx.changedFails(errReadSlow)
	c := e.gatelessCard("main.go")
	e.landNow()
	require.False(t, e.cardNow(c.ID).Landing.UnreadAt.IsZero())

	e.fx.changedFails(nil)
	clk.advance(pullTick)
	e.landNow()

	assert.Equal(t, []string{"fs_dev>main"}, e.fx.landed())
	assert.True(t, e.cardNow(c.ID).Landing.UnreadAt.IsZero())
}

func TestScanSurvivesARestartAndEndsWithTheRound(t *testing.T) {
	e, _ := newStillEnv(t)
	b := e.mergeGate(time.Hour, opusModel)
	e.setRisk(b, secretsRule)
	c := e.toMerge(b, "Ship")
	e.fx.changes(c.ID, "tip1", keychainFile)
	e.tick()

	e.restart()

	assert.Equal(t, []RiskMark{{Label: "secrets", Path: keychainFile}}, e.cardNow(c.ID).Risk.Marks)
	args := moveArgs{Card: c.ID, Step: "dev"}
	_, err := moveCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	assert.Nil(t, e.cardNow(c.ID).Risk)
}
