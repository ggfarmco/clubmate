package main

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func line(key string, after ...string) CutCard {
	return CutCard{Key: key, Title: "Card " + key, Text: "Build " + key + ".", Files: []string{"pkg/shared.go"}, Lines: 100, After: after}
}

var acceptLine = CutCard{Key: "land", Title: "Accept and land", Text: "Check the whole.", Last: true}

// epic stores a card that became an epic, as the answer to its list does.
func (e *pullEnv) epic(b Board, lands string, lines ...CutCard) Card {
	c, err := e.a.store.addCard(e.t.Context(), testWS, Card{
		Board: b.ID, Title: "Catalog", Step: "architect", State: stateEpic, Since: e.a.now(), Requester: userLocal, BroughtBy: userLocal,
		Epic: &Epic{Name: "catalog", Lands: lands, Base: "feat/x", Cards: lines},
	})
	require.NoError(e.t, err)
	return c
}

func (e *pullEnv) fail(prefix string) {
	e.kv.mu.Lock()
	defer e.kv.mu.Unlock()
	e.kv.failPrefix = prefix
}

func (e *pullEnv) made(epic Card, n int) []Card {
	e.t.Helper()
	e.a.poke(testWS)
	testutil.Eventually(e.t, func() bool { return len(e.a.store.membersOf(testWS, epic.ID)) == n }, waitFor)
	return e.a.store.membersOf(testWS, epic.ID)
}

func (e *pullEnv) becomes(c Card, want string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return e.get(c.ID).State == want }, waitFor)
}

func (e *pullEnv) end(c Card, state string) {
	_, err := e.a.store.mutateCard(e.t.Context(), testWS, c.ID, func(c *Card) error {
		if c.State = state; state == stateDone {
			c.Step, c.Landing = "done", &Landing{Commit: fmt.Sprintf("%09d", c.Number)}
		}
		return nil
	})
	require.NoError(e.t, err)
	e.a.poke(testWS)
}

func TestAnEpicMakesItsBranchAndCardsOnce(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.fx.Set(func(f *fakeExecutor) { f.Local = []string{"feat/x", "epic/1-catalog"} })
	epic := e.epic(b, landsBranch, line("a"), line("b", "a"), line("c", "b"), acceptLine)
	e.fail("card/" + testWS + "/" + epicID(epic.ID, 3))
	e.made(epic, 2)
	lines := e.get(epic.ID).Epic.Cards
	e.restart()
	assert.Error(t, e.a.pullOnce(t.Context(), testWS), "the storage still refuses card 3")
	assert.Len(t, e.a.store.membersOf(testWS, epic.ID), 2)
	e.fail("")
	cards := e.made(epic, 4)
	next := e.card(b, "analyst", "Next", time.Now())

	assert.Equal(t, lines, e.get(epic.ID).Epic.Cards)
	for i, c := range cards {
		assert.Equal(t, []any{lines[i].ID, lines[i].Number}, []any{c.ID, c.Number})
	}
	assert.Equal(t, cards[3].Number+1, next.Number)
	require.Len(t, e.fx.Made, 1)
	assert.Equal(t, EpicBase{Workspace: testWS, Key: epic.ID + epicSuffix, Branch: "epic/1-catalog-2", Base: "feat/x"}, e.fx.Made[0])
	assert.Equal(t, []string{"epic/1-catalog-2", "feat/x"}, []string{cards[0].Base, cards[3].Base})
	assert.Equal(t, []string{"analyst", "dev"}, []string{cards[0].Step, cards[3].Step})
}

func TestACardNeverStartsBeforeTheOneBelowItOnTheList(t *testing.T) {
	e := newPullEnv(t)
	e.agent(agentWriteArgs{Name: "An", Roles: []string{"Analyst"}})
	e.agent(agentWriteArgs{Name: "Another", Roles: []string{"Analyst"}})
	epic := e.epic(e.board(), landsEach, line("a", "b"), line("b"))
	e.fail("card/" + testWS + "/" + epicID(epic.ID, 2))
	a := e.made(epic, 1)[0]
	never := func() {
		t.Helper()
		e.a.poke(testWS)
		testutil.Never(t, func() bool { return len(e.fx.Started()) > 0 }, quietTime)
		assert.Equal(t, stateWaitsForCard, e.get(a.ID).State)
	}
	never()
	e.restart()
	_ = e.a.pullOnce(t.Context(), testWS)
	never()
	e.fail("")
	b := e.made(epic, 2)[1]
	assert.Equal(t, b.ID, e.starts(1)[0].Card)
	e.end(b, stateDone)
	assert.Equal(t, a.ID, e.starts(2)[1].Card)
}

func TestABranchThatGitRefusesCanBeTriedAgain(t *testing.T) {
	e, clk := newClockEnv(t)
	for _, role := range []string{"Analyst", "Architect", "Developer"} {
		e.agent(agentWriteArgs{Name: role, Roles: []string{role}})
	}
	b := e.board()
	e.fx.Set(func(f *fakeExecutor) { f.MakeBaseErr = errors.New("disk full") })
	epic := e.epic(b, landsBranch, line("a"), line("b", "a"), acceptLine)
	testutil.Eventually(t, func() bool {
		clk.advance(pullTick)
		e.a.poke(testWS)
		return e.get(epic.ID).State == stateBlocked
	}, waitFor)
	assert.Contains(t, e.get(epic.ID).Why, "disk full")
	assert.Empty(t, e.a.store.membersOf(testWS, epic.ID))

	act := func(act string) error {
		_, err := brokenCommand(e.a, t.Context(), userCmd(nil), brokenArgs{Card: epic.ID, Act: act})
		return err
	}
	assert.ErrorIs(t, act(actByHand), errEpicHasNoStep)
	assert.ErrorIs(t, act(actToAnalyst), errEpicHasNoStep)
	assert.ErrorIs(t, act(actWontDo), errEndsEpic)
	assert.Len(t, brokenActs(b, e.get(epic.ID)), 1)
	e.fx.Set(func(f *fakeExecutor) { f.MakeBaseErr, f.Local = nil, []string{"feat/x", "epic/1-catalog"} })
	require.NoError(t, act(actMoreRounds))
	assert.Equal(t, stateEpic, e.get(epic.ID).State)
	assert.Empty(t, e.fx.Started())
	e.made(epic, 3)
	assert.Equal(t, "epic/1-catalog", e.get(epic.ID).Epic.Branch)
	testutil.Eventually(t, func() bool { return len(e.fx.Started()) == 1 }, waitFor)
	assert.NotEqual(t, epic.ID, e.fx.Started()[0].Card)
}

func TestAcceptAndLandWaitsForEveryCardAndEndsTheEpic(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	e.fx.Set(func(f *fakeExecutor) { f.Local = []string{"feat/x"} })
	var lines []CutCard
	for i := range 19 {
		lines = append(lines, line(fmt.Sprintf("c%d", i)))
	}
	epic := e.epic(b, landsBranch, append(lines, acceptLine)...)
	cards := e.made(epic, 20)
	accept := cards[19]
	added := e.card(b, "qa", "Added", time.Now())
	_, err := e.a.store.mutateCard(t.Context(), testWS, added.ID, func(c *Card) error { enterEpic(c, e.get(epic.ID), InEpic{}); return nil })
	require.NoError(t, err)
	outside := e.card(b, "qa", "Outside", time.Now())
	_, err = e.waitOn("", cardWaitArgs{Card: outside.ID, On: []string{"1"}, Step: "qa"})
	require.NoError(t, err)

	claims := func() bool {
		step, _ := stepOf(b, "dev")
		_, ok, err := e.a.claimCard(t.Context(), testWS, b, accept.ID, step, dev.address(), route{Runtime: runtimeClaude}, branchFrom{read: true, base: "feat/x"})
		require.NoError(t, err)
		return ok
	}
	_, err = e.waitOn("", cardWaitArgs{Card: accept.ID, Start: true})
	require.ErrorContains(t, err, "it waits for the cards of epic #1")
	_, err = e.waitOn("", cardWaitArgs{Card: accept.ID, On: []string{"2"}, Remove: true})
	require.ErrorContains(t, err, "it waits for the cards of epic #1")
	// The cards hold it also when no wait is written.
	_, err = e.a.store.mutateCard(t.Context(), testWS, accept.ID, func(c *Card) error { c.After, c.State = nil, stateQueued; return nil })
	require.NoError(t, err)
	assert.False(t, claims())
	e.a.poke(testWS)
	testutil.Eventually(t, func() bool { return len(e.get(accept.ID).openWaits()) == 20 }, waitFor)
	for i, c := range append(cards[:19:19], added) {
		assert.False(t, claims(), c.Number)
		if i == 0 {
			e.end(c, stateWontDo)
			continue
		}
		e.end(c, stateDone)
	}
	assert.Equal(t, accept.ID, e.starts(1)[0].Card)
	assert.Contains(t, e.fx.Started()[0].Prompt, "19 cards landed in epic/1-catalog, 1 was left out.")
	assert.NotContains(t, e.fx.Started()[0].Prompt, "not in feat/x, where")
	assert.Equal(t, stateEpic, e.get(epic.ID).State)
	assert.Equal(t, stateWaitsForCard, e.get(outside.ID).State)

	e.end(accept, stateDone)
	e.becomes(epic, stateDone)
	testutil.Eventually(t, func() bool { return !e.get(epic.ID).Epic.BranchReady }, waitFor)
	testutil.Eventually(t, func() bool { return e.get(outside.ID).State != stateWaitsForCard }, waitFor)
	assert.Contains(t, e.a.store.waitFacts(testWS, e.get(outside.ID), b, ""), fmt.Sprintf("#1 is in feat/x as %09d", accept.Number))
}

func TestACircleThroughAnEpicIsRefused(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsEach, line("a"), line("b", "a"))
	cards := e.made(epic, 2)
	x := e.card(b, "analyst", "X", time.Now())
	_, err := e.waitOn("", cardWaitArgs{Card: x.ID, On: []string{"1"}})
	require.NoError(t, err)
	_, err = e.waitOn("", cardWaitArgs{Card: cards[1].ID, On: []string{x.ID}})
	require.ErrorContains(t, err, "would wait for each other")
	fresh := Card{ID: "fc_new", Board: b.ID, Step: "analyst", State: stateQueued}
	enterEpic(&fresh, e.get(epic.ID), InEpic{})
	_, err = e.a.store.recordAfter(testWS, &fresh, b, waitCaller{User: true}, []waitAsk{{On: x.ID}})
	require.ErrorContains(t, err, "would wait for each other")
	_, err = e.waitOn("", cardWaitArgs{Card: epic.ID, On: []string{x.ID}})
	require.ErrorIs(t, err, errWaitIsEpic)
}

func TestTheRiskLabelsOfABigCardGoToTheCardsThatAsk(t *testing.T) {
	for lands, want := range map[string][]int{landsEach: {1, 1}, landsBranch: {0, 0, 1}} {
		e := newPullEnv(t)
		b := e.board()
		b, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Risk = []RiskRule{{Label: "secrets"}}; return nil })
		require.NoError(t, err)
		lines := []CutCard{line("a"), line("b", "a")}
		if lands == landsBranch {
			lines = append(lines, acceptLine)
		}
		x := e.card(b, "analyst", "X", time.Now())
		e.fail("seq/")
		epic := Card{ID: "fc_epic", Number: 9, Board: b.ID, Title: "Big", Step: "architect", State: stateEpic, Conditions: []string{"secrets", "map-change"}, After: []CardWait{{Card: x.ID, No: x.Number, Step: "analyst", By: userLocal}}, Epic: &Epic{Name: "big", Lands: lands, Cards: lines}}
		_, err = e.a.store.putNewLocked(t.Context(), testWS, epic)
		require.NoError(t, err)
		e.fail("")
		var got []int
		for _, c := range e.made(epic, len(lines)) {
			got = append(got, len(c.Conditions))
		}
		assert.Equal(t, want, got)
		cards := e.a.store.membersOf(testWS, epic.ID)
		assert.Equal(t, x.ID, cards[0].After[0].Card)
		assert.Len(t, cards[1].After, 1)
		testutil.Eventually(t, func() bool { return len(e.get(epic.ID).openWaits()) == 0 }, waitFor)
	}
}
