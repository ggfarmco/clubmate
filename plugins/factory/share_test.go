package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

type pending struct {
	queued, asked, landing, woken Card
}

func (e *teamEnv) pendingWork(kv *memKV, b Board) pending {
	t := e.t
	kv.mu.Lock()
	key := shareKey(testWS, b.ID)
	share, shared := kv.data[key]
	delete(kv.data, key)
	kv.mu.Unlock()
	a := newTestAppOn(t, kv, e.clk.now)
	a.wire(newFakeExecutor(), e.host)
	defer a.stopWork()
	add := func(step, state, title string) Card {
		c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: title, Step: step, State: state, Requester: userLocal, BroughtBy: userLocal})
		require.NoError(t, err)
		return c
	}
	_, err := agentWriteCommand(a, t.Context(), agentCmd(nil), agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}})
	require.NoError(t, err)
	var p pending
	p.queued = add("dev", stateQueued, "Queued")
	p.asked, _ = a.waitAtGate(t, b)
	p.landing = add("merge", stateQueued, "Landing")
	require.NoError(t, a.rememberRun(t.Context(), testWS, p.landing.ID, pastRun{Run: "fs_land", Step: "dev", Agent: devAgent}))
	p.landing, err = a.store.mutateCard(t.Context(), testWS, p.landing.ID, func(c *Card) error {
		c.Landing = &Landing{Go: true}
		return nil
	})
	require.NoError(t, err)
	p.woken = add("qa", stateBlocked, "Woken")
	require.NoError(t, a.rememberRun(t.Context(), testWS, p.woken.ID, pastRun{Run: "fs_wake", Step: "qa", Agent: devAgent}))
	require.NoError(t, a.store.putWake(t.Context(), testWS, heldWake{ID: "fw_1", Card: p.woken.ID, Run: "fs_wake", Agent: devAgent, Text: "look", At: a.now()}))
	if shared {
		kv.mu.Lock()
		kv.data[key] = share
		kv.mu.Unlock()
	}
	return p
}

func (e *teamEnv) allWorkStarts(fx *fakeExecutor, a *app, p pending) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool {
		a.tick(e.t.Context(), testWS)
		return len(fx.Started()) == 2 && len(fx.landed()) == 1 && len(fx.Delivered()) == 1
	}, waitFor)
	cards := []string{fx.Started()[0].Card, fx.Started()[1].Card}
	assert.ElementsMatch(e.t, []string{p.queued.ID, p.asked.ID}, cards)
}

func (e *teamEnv) stopped(a *app, board, reason string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool {
		sh, _ := a.store.share(testWS, board)
		return sh.StopReason == reason && a.stoppedHere(testWS, board)
	}, waitFor)
}

func TestMoveThereAndBackKeepsEverything(t *testing.T) {
	e := newTeamEnv(t)
	e.fast.records = 3
	e.reopen("mac-1")
	b := e.board()
	var cards []Card
	for _, title := range []string{"One", "Two", "Three"} {
		c := e.a.testCard(t, b, "qa", stateBlocked)
		cards = append(cards, c)
		for range 4 {
			e.post(c.ID, title+" says more")
		}
	}
	var lost atomic.Int32
	e.link.mu.Lock()
	e.link.lose = func(method string, n int) bool {
		if method != boardwire.MethodPublish || n%2 == 0 {
			return false
		}
		lost.Add(1)
		return true
	}
	e.link.mu.Unlock()

	before := e.here(b.ID)
	e.share(b)

	assert.Greater(t, lost.Load(), int32(2), "answers were lost on the way")

	require.NoError(t, e.a.shareReturn(t.Context(), testWS, b.ID))
	testutil.Eventually(t, func() bool {
		_, on := e.a.store.share(testWS, b.ID)
		return !on && e.a.feedOf(testWS, b.ID) == nil
	}, waitFor)
	left, err := e.srv.Boards(t.Context())
	require.NoError(t, err)
	assert.Equal(t, boardwire.BoardRetired, left[0].State)
	assert.Zero(t, left[0].Records)
	after := e.here(b.ID)
	for _, c := range cards {
		assert.Equal(t, 4, e.a.tl.count(testWS, c.ID))
		assert.Equal(t, before[boardwire.EntryKey(c.ID, 3)], after[boardwire.EntryKey(c.ID, 3)], "the texts are the same")
	}
}

func TestCrashAtEachWriteLosesAndDoublesNothing(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	first := e.a.testCard(t, b, "qa", stateBlocked)
	e.post(first.ID, "zero")
	e.fast.records = 2
	e.a.stopWork()
	whole := false
	for n := 1; !whole; n++ {
		require.Less(t, n, 200)
		start := e.kv.copy()
		kv := &dyingKV{memKV: start, left: n}
		e.fx = newFakeExecutor()
		e.a = e.open(kv, "mac-1", e.fx)
		err := e.a.shareStart(t.Context(), testWS, b.ID, e.team, nil)
		if err == nil {
			_, err = e.a.tl.append(t.Context(), testWS, first.ID, Entry{Kind: entryPost, By: userLocal, Text: "one"})
		}
		if err == nil {
			_, err = e.a.store.mutateCard(t.Context(), testWS, first.ID, func(c *Card) error { c.Title = "Changed"; return nil })
		}
		testutil.Eventually(t, func() bool {
			sh, _ := e.a.store.share(testWS, b.ID)
			whole = err == nil && sh.Phase == phaseLive && len(sh.Sending) == 0 && e.same(b.ID)
			return kv.died() || whole
		}, waitFor)
		whole = whole && !kv.died()
		e.a.stopWork()

		e.fx = newFakeExecutor()
		e.a = e.open(start, "mac-1", e.fx)
		if _, on := e.a.store.share(testWS, b.ID); !on {
			require.NoError(t, e.a.shareStart(t.Context(), testWS, b.ID, e.team, nil))
		}
		sh := e.live(b.ID)
		require.Empty(t, sh.StopReason, "write %d", n)
		require.Len(t, e.there(b.ID), len(e.here(b.ID)))
		require.NoError(t, e.a.shareReturn(t.Context(), testWS, b.ID))
		testutil.Eventually(t, func() bool { _, on := e.a.store.share(testWS, b.ID); return !on }, waitFor)
		e.a.stopWork()
	}
}

func TestTheCopyStartsNothing(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	e.a.stopWork()
	e.sleep(2 * time.Hour)
	p := e.pendingWork(e.kv, b)
	e.sleep(2 * time.Hour)

	fx := newFakeExecutor()
	copied := e.open(e.kv.copy(), "mac-2", fx)
	testutil.Eventually(t, func() bool { return copied.stoppedHere(testWS, b.ID) }, waitFor)
	for range 3 {
		copied.tick(t.Context(), testWS)
	}
	_, err := copied.store.mutateCard(t.Context(), testWS, p.queued.ID, func(*Card) error { return nil })
	require.ErrorIs(t, err, engineElsewhere{mac: "MacBook mac-1"})
	assert.Empty(t, copied.needList(testWS))
	e.quiet(fx)
	asks := func(a *app, card string) any {
		out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: cmdid.FactoryRunsHere, WorkspaceID: testWS, Args: asJSON(t, runsHereArgs{Card: card})})
		require.NoError(t, err)
		return out
	}
	assert.Equal(t, runsHereReply{Mac: "MacBook mac-1", Known: true}, asks(copied, p.queued.ID))
	assert.Equal(t, runsHereReply{Here: true}, asks(copied, "fc_unknown"))

	e.reopen("mac-1")
	assert.Equal(t, runsHereReply{Here: true, Known: true}, asks(e.a, p.queued.ID))
	e.a.tick(t.Context(), testWS)
	e.allWorkStarts(e.fx, e.a, p)
}

func TestTheOldMacStartsNothingAfterTakeOver(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	e.a.stopWork()
	kv := e.kv.copy()
	newFx := newFakeExecutor()
	newMac := e.open(kv, "mac-2", newFx)
	require.NoError(t, newMac.engineTake(t.Context(), testWS, b.ID))
	testutil.Eventually(t, func() bool { state, _ := newMac.engineState(testWS, b.ID); return state == engineRuns }, waitFor)

	e.pendingWork(e.kv, b)
	e.sleep(2 * time.Hour)
	e.reopen("mac-1")
	e.a.tick(t.Context(), testWS)
	e.stopped(e.a, b.ID, stopMoved)
	e.a.tick(t.Context(), testWS)
	e.quiet(e.fx)

	c, err := newMac.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "On the new Mac", Step: "qa", State: stateBlocked})
	require.NoError(t, err)
	old := e.a
	e.a = newMac
	e.live(b.ID)
	assert.Contains(t, e.there(b.ID), "card/"+c.ID)
	e.a = old
}

func TestOldStorageIsRefusedAndABackupIsNot(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	c := e.a.testCard(t, b, "qa", stateBlocked)
	e.share(b)
	backup := filepath.Join(t.TempDir(), "b.tar.gz")
	require.NoError(t, e.srv.Backup(t.Context(), backup))
	e.a.stopWork()
	old := e.kv.copy()
	e.reopen("mac-1")
	e.post(c.ID, "newer than the copy")
	e.live(b.ID)
	e.a.stopWork()

	restored := e.open(old, "mac-1", newFakeExecutor())
	restored.poke(testWS)
	e.stopped(restored, b.ID, stopOld)
	restored.stopWork()

	require.NoError(t, e.srv.Restore(t.Context(), backup))
	e.reopen("mac-1")
	sh := e.live(b.ID)
	assert.Empty(t, sh.StopReason)
	assert.Contains(t, e.there(b.ID), boardwire.EntryKey(c.ID, 0))
}

func TestRestoredServerDoesNotLetARemovedPersonIn(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	anna, annaKey := e.watcher(b.ID, "Anna")
	backup := filepath.Join(t.TempDir(), "b.tar.gz")
	require.NoError(t, e.srv.Backup(t.Context(), backup))
	sh, _ := e.a.store.share(testWS, b.ID)
	owner, err := e.a.teams.client(t.Context(), sh.Server, b.ID)
	require.NoError(t, err)
	me := boardwire.MeReply{}
	require.NoError(t, anna.call(t.Context(), boardwire.MethodMe, "", struct{}{}, &me))
	require.NoError(t, owner.call(t.Context(), boardwire.MethodPersonRemove, b.ID, boardwire.PersonRemoveArgs{Engine: sh.Engine, Person: me.Person}, nil))
	_, err = e.a.store.mutateShare(t.Context(), testWS, b.ID, func(sh *boardShare) error {
		sh.People = append(sh.People, person{ID: me.Person, Name: "Anna", Level: boardwire.LevelWatches, State: boardwire.MemberRemoved, Key: annaKey})
		return nil
	})
	require.NoError(t, err)

	require.NoError(t, e.srv.Restore(t.Context(), backup))
	testutil.Eventually(t, func() bool {
		left, err := e.srv.Boards(t.Context())
		return err == nil && !left[0].Restored
	}, waitFor)
	refusal := &boardwire.Error{Code: boardwire.CodeNoAccess}
	assert.ErrorIs(t, anna.call(t.Context(), boardwire.MethodChanges, b.ID, boardwire.ChangesArgs{}, nil), refusal)
}

func (e *teamEnv) watcher(board, name string) (*boardClient, []byte) {
	t := e.t
	sh, _ := e.a.store.share(testWS, board)
	owner, err := e.a.teams.client(t.Context(), sh.Server, board)
	require.NoError(t, err)
	var inv boardwire.InviteNewReply
	require.NoError(t, owner.call(t.Context(), boardwire.MethodInviteNew, board, boardwire.InviteNewArgs{Engine: sh.Engine, Level: boardwire.LevelWatches}, &inv))
	guest, err := newBoardClient(sh.Server, nil)
	require.NoError(t, err)
	key := append([]byte(name), make([]byte, 32-len(name))...)
	got, err := guest.join(t.Context(), boardwire.JoinArgs{Code: inv.Code, Name: name, Kind: boardwire.DeviceMac, Device: name + "'s Mac", Key: key})
	require.NoError(t, err)
	require.NoError(t, owner.call(t.Context(), boardwire.MethodJoinConfirm, board, boardwire.JoinAnswerArgs{Engine: sh.Engine, Join: got.Join, Key: key}, nil))
	guest, err = newBoardClient(sh.Server, []byte(got.Token))
	require.NoError(t, err)
	return guest, key
}

func TestAfterASleepNothingStartsBeforeTheAnswer(t *testing.T) {
	wakes := map[string]func(e *teamEnv, p pending){
		"event": func(e *teamEnv, p pending) {
			e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: p.woken.ID, Run: "fs_other"})
		},
		"poke": func(e *teamEnv, _ pending) { e.a.poke(testWS) },
		"tick": func(e *teamEnv, _ pending) { e.a.tick(e.t.Context(), testWS) },
	}
	for name, wake := range wakes {
		t.Run(name, func(t *testing.T) {
			e := newTeamEnv(t)
			e.fast.ping = time.Hour
			b := e.board()
			e.share(b)
			e.a.stopWork()
			p := e.pendingWork(e.kv, b)
			e.sleep(2 * time.Hour)
			release := e.link.hold(boardwire.MethodConnect)
			defer release()
			e.fx = newFakeExecutor()
			e.a = e.open(e.kv, "mac-1", e.fx)
			testutil.Eventually(t, func() bool { return e.link.count(boardwire.MethodConnect) > 1 }, waitFor)
			wake(e, p)
			testutil.Never(t, func() bool { return e.fx.busy() }, quietTime)
			release()
			testutil.Eventually(t, func() bool { return len(e.fx.landed()) == 1 }, waitFor)
			e.allWorkStarts(e.fx, e.a, p)

			defer e.link.hold(boardwire.MethodConnect)()
			e.sleep(time.Hour)
			wake(e, p)
			assert.ErrorIs(t, e.a.guard(noWait(t.Context()), testWS, b.ID), errEngineWaits)
		})
	}
}

func (e *teamEnv) working(b Board, run string) Card {
	c := e.a.testCard(e.t, b, "dev", stateBlocked)
	require.NoError(e.t, e.a.store.setClaimLocked(e.t.Context(), testWS, claim{Card: c.ID, Step: "dev", Agent: devAgent, Run: run, Started: true, Tries: 1}))
	c, err := e.a.store.mutateCard(e.t.Context(), testWS, c.ID, func(c *Card) error { c.State = stateWorking; return nil })
	require.NoError(e.t, err)
	return c
}

func (e *teamEnv) waiting() (Board, Card, func()) {
	b := e.board()
	c := e.working(b, "fs_1")
	e.share(b)
	release := e.link.hold(boardwire.MethodConnect)
	e.t.Cleanup(release)
	e.sleep(time.Hour)
	return b, c, release
}

func TestAnEventInTheWaitIsAppliedAfterIt(t *testing.T) {
	e := newTeamEnv(t)
	e.fast.ping = time.Hour
	e.reopen("mac-1")
	_, c, release := e.waiting()
	local := e.working(e.board(), "fs_2")

	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Text: "Which one?"})
	e.fx.Push(ExecEvent{Kind: execAnswered, Workspace: testWS, Card: c.ID, Run: "fs_1"})
	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Text: "And this?"})
	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: local.ID, Run: "fs_2", Text: "Here?"})
	testutil.Eventually(t, func() bool { return e.cardNow(local.ID).State == stateAsksYou }, waitFor)
	assert.Equal(t, stateWorking, e.cardNow(c.ID).State)

	release()
	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).Ask == "And this?" }, waitFor)
	assert.Len(t, e.a.store.requestsOf(testWS, c.ID), 2, "the first question was asked and answered before the second")
}

func TestStepDoneInTheWaitPasses(t *testing.T) {
	e := newTeamEnv(t)
	e.fast.ping = time.Hour
	e.reopen("mac-1")
	_, c, release := e.waiting()
	e.fx.Set(func(f *fakeExecutor) { f.Callers["agt_1"] = "fs_1" })
	time.AfterFunc(100*time.Millisecond, release)
	_, err := e.stepDone("agt_1", c.ID, "qa")
	require.NoError(t, err)
	assert.Equal(t, "qa", e.cardNow(c.ID).Step)
}

func TestALoopCallForAWaitingBoardReturnsAtOnce(t *testing.T) {
	e := newTeamEnv(t)
	e.fast.ping = time.Hour
	e.reopen("mac-1")
	_, c, _ := e.waiting()
	start := time.Now()
	_, err := e.a.store.mutateCard(noWait(t.Context()), testWS, c.ID, func(*Card) error { return nil })
	require.ErrorIs(t, err, errEngineWaits)
	assert.Less(t, time.Since(start), testutil.Timeout(time.Second))

	local := e.card(e.board(), "dev", "Local", e.clk.now())
	e.developer("Dev")
	e.a.poke(testWS)
	assert.Equal(t, local.ID, e.starts(1)[0].Card)
}

func TestASleepInsideAnActionLeavesNoHalfWrite(t *testing.T) {
	e := newTeamEnv(t)
	e.fast.ping = time.Hour
	e.reopen("mac-1")
	b := e.board()
	c := e.a.testCard(t, b, "qa", stateBlocked)
	e.share(b)
	other := e.open(e.kv.copy(), "mac-2", newFakeExecutor())
	require.NoError(t, other.engineTake(t.Context(), testWS, b.ID))

	ctx := withAction(t.Context())
	_, err := e.a.store.mutateCard(ctx, testWS, c.ID, func(c *Card) error { c.Title = "Moved"; return nil })
	require.NoError(t, err)
	e.sleep(time.Hour)
	_, err = e.a.tl.append(ctx, testWS, c.ID, Entry{Kind: entryPost, By: userLocal, Text: "said"})
	require.NoError(t, err)
	_, err = e.a.tl.append(withAction(t.Context()), testWS, c.ID, Entry{Kind: entryPost, By: userLocal, Text: "too late"})
	require.ErrorAs(t, err, &engineElsewhere{})
}

func TestPostAndStepDoneOnAStoppedBoardChangeNothing(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	c := e.working(b, "fs_1")
	e.share(b)
	e.a.stopEngine(t.Context(), testWS, b.ID, stopMoved)
	e.fx.Set(func(f *fakeExecutor) { f.Callers["agt_1"] = "fs_1" })

	post := userCmd(threadPostArgs{Card: c.ID, Text: "@Developer look"})
	post.ID = "factory.thread-post"
	_, err := e.a.command(t.Context(), nil, post)
	require.ErrorAs(t, err, &engineElsewhere{})

	done := agentCmd(stepDoneArgs{Card: c.ID, Next: "qa"})
	done.ID, done.Caller = "factory.step-done", "agt_1"
	_, err = e.a.command(t.Context(), nil, done)
	require.ErrorContains(t, err, "Stop here and do not try again")

	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: "fs_1"})
	testutil.Never(t, func() bool { return e.a.tl.count(testWS, c.ID) > 0 || e.fx.busy() }, quietTime)
	assert.Equal(t, "dev", e.cardNow(c.ID).Step)
	e.quiet(e.fx)
}

func TestAMentionReopensNoSessionOfABoardThatMovedAway(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	c := e.a.testCard(t, b, "qa", stateBlocked)
	require.NoError(t, e.a.store.setPastLocked(t.Context(), testWS, c.ID, pastRun{Run: "fs_1", Step: "dev", Agent: "guest:Anna", Ended: true}))
	e.share(b)
	e.fx.Set(func(f *fakeExecutor) {
		f.OnReopen = func() { e.a.stopEngine(context.Background(), testWS, b.ID, stopMoved) }
	})
	wake := heldWake{Card: c.ID, Run: "fs_1", Agent: "guest:Anna", Text: "why?", Mention: true}

	delivered, err := e.a.deliverOrHold(t.Context(), testWS, wake)
	require.NoError(t, err)
	assert.False(t, delivered)
	assert.Equal(t, []string{"fs_1"}, e.fx.Reopened())
	require.Len(t, e.a.store.wakeList(testWS), 1)

	require.NoError(t, e.a.store.endPast(t.Context(), testWS, c.ID, "fs_1"))
	e.a.deliverHeld(t.Context(), testWS)
	assert.Equal(t, []string{"fs_1"}, e.fx.Reopened())
	assert.Empty(t, e.fx.Delivered())
}

func TestABoardWithNoShareAsksNobody(t *testing.T) {
	e := newTeamEnv(t)
	e.card(e.board(), "dev", "Local", e.clk.now())
	e.developer("Dev")
	e.sleep(time.Hour)
	e.a.poke(testWS)
	e.starts(1)
	e.a.tick(t.Context(), testWS)
	assert.Zero(t, e.asks.Load())
	assert.Equal(t, []string{boardwire.PathJoin}, e.link.calls)
}

func TestAMacThatCannotBeToldStartsNothingUntilItCan(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	c := e.working(b, "fs_1")
	e.share(b)
	e.a.stopWork()
	e.developer("Dev")
	queued := e.card(b, "dev", "Queued", e.clk.now())
	e.fx = newFakeExecutor()
	e.a = e.open(e.kv, "", e.fx)
	testutil.Eventually(t, func() bool {
		state, why := e.a.engineState(testWS, b.ID)
		return state == engineStopped && errors.Is(why, errNoMac)
	}, waitFor)
	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: "fs_1"})
	testutil.Never(t, func() bool { return e.fx.busy() }, quietTime)

	e.a.engines.platformID = func(context.Context) (string, error) { return "mac-1", nil }
	e.a.tick(t.Context(), testWS)
	assert.Equal(t, queued.ID, e.starts(1)[0].Card)
	testutil.Eventually(t, func() bool { return slices.Contains(e.fx.told(), "fs_1") }, waitFor)
}

func TestABoardThatComesBackAsksWhatItsRunsDid(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	c := e.working(b, "fs_1")
	e.share(b)
	testutil.Eventually(t, func() bool { return len(e.fx.told()) == 1 }, waitFor)
	require.True(t, e.a.backlogCard(testWS, b, c).Working)
	e.a.stopEngine(t.Context(), testWS, b.ID, stopMoved)
	e.a.tick(t.Context(), testWS)
	assert.False(t, e.a.backlogCard(testWS, b, c).Working, "the work goes on at another Mac")

	require.NoError(t, e.a.engineTake(t.Context(), testWS, b.ID))
	testutil.Eventually(t, func() bool { return slices.Equal(e.fx.told(), []string{"fs_1", "fs_1"}) }, waitFor)
}

func TestTakeOverOfABoardThatTheServerRetired(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	c := e.a.testCard(t, b, "qa", stateBlocked)
	e.share(b)
	e.a.stopWork()
	other := e.open(e.kv.copy(), "mac-2", newFakeExecutor())
	require.NoError(t, other.engineTake(t.Context(), testWS, b.ID))
	testutil.Eventually(t, func() bool { state, _ := other.engineState(testWS, b.ID); return state == engineRuns }, waitFor)
	require.NoError(t, other.shareReturn(t.Context(), testWS, b.ID))
	testutil.Eventually(t, func() bool { _, shared := other.store.share(testWS, b.ID); return !shared }, waitFor)
	other.stopWork()

	e.reopen("mac-1")
	e.stopped(e.a, b.ID, stopMoved)
	require.NoError(t, e.a.engineTake(t.Context(), testWS, b.ID))
	e.live(b.ID)
	assert.Contains(t, e.there(b.ID), "card/"+c.ID)
}

func TestTakingABoardBackWhileAnotherBoardWorks(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	f := &boardFeed{a: e.a, ws: testWS, board: b.ID, wake: make(chan struct{}, 1), cards: map[string]bool{}}
	var left atomic.Int32
	both := func(act func()) {
		left.Add(1)
		go func() {
			for range 20_000 {
				act()
			}
			left.Add(-1)
		}()
	}
	both(func() { f.ends() })
	both(func() {
		e.a.store.mu.Lock()
		defer e.a.store.mu.Unlock()
		e.a.touchFeeds(testWS, "", b.ID)
	})
	testutil.Eventually(t, func() bool { return left.Load() == 0 }, waitFor)
}

func TestAFileThatChangedAfterTheCheckDoesNotGoUp(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	sh := e.share(b)
	path := writeFile(t, filepath.Join(t.TempDir(), "plan.md"), "# Plan")
	file, err := readShared(path, true, scrubber{})
	require.NoError(t, err)
	writeFile(t, path, "# Another text")
	client, err := e.a.teams.client(t.Context(), sh.Server, b.ID)
	require.NoError(t, err)
	f := &boardFeed{a: e.a, ws: testWS, board: b.ID}
	put := []boardwire.Record{{Blobs: []string{file.SHA256}}}

	require.ErrorIs(t, f.putFiles(t.Context(), client, scrubber{}, put, map[string]sharedFile{file.SHA256: file}), errFileMoved)
}
