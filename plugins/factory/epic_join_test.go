package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func addTo(a *app, t *testing.T, cmd pluginsdk.CommandRun, args cardAddArgs) (Card, string, error) {
	t.Helper()
	out, err := cardAddCommand(a, t.Context(), cmd, args)
	switch c := out.(type) {
	case Card:
		return c, "", err
	case cardAdded:
		return c.Card, c.Text, err
	}
	return Card{}, "", err
}

func (e *pullEnv) stops(run string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return strings.Contains(strings.Join(e.fx.Stopped(), " "), run) }, waitFor)
}

func TestACardThatJoinsParksAcceptAndLandAndItsSessionGoesOnLater(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsBranch, line("a"), acceptLine)
	cards := e.made(epic, 2)
	e.end(cards[0], stateDone)
	branch := e.get(epic.ID).Epic.Branch
	e.fx.Set(func(f *fakeExecutor) { f.Local = []string{"feat/x", branch} })
	e.developer("Dev")
	e.a.poke(testWS)
	run := e.starts(1)[0].Run

	late, _, err := addTo(e.a, t, userCmd(nil), cardAddArgs{Board: b.ID, Title: "Late", Base: branch})
	require.NoError(t, err)
	e.stops(run)
	last := e.get(cards[1].ID)
	assert.Equal(t, stateWaitsForCard, last.State)
	assert.Equal(t, "dev", last.Step)
	assert.Equal(t, []string{late.ID}, []string{last.holding(b)[0].Card})
	assert.Equal(t, branch, late.Base)
	assert.True(t, late.InEpic.Shared)
	e.restart()
	e.end(late, stateDone)
	testutil.Eventually(t, func() bool { return len(e.fx.Reopened()) > 0 }, waitFor)
	assert.Equal(t, []string{run}, e.fx.Reopened())
	cl, held := e.a.store.claim(testWS, last.ID)
	assert.True(t, held)
	assert.Equal(t, run, cl.Run)

	e.fx.Set(func(f *fakeExecutor) { f.Callers = map[string]string{"agt_x": run} })
	cmd := agentCmd(nil)
	cmd.Caller = "agt_x"
	_, err = e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Automation.On = false; return nil })
	require.NoError(t, err)
	_, _, err = addTo(e.a, t, cmd, cardAddArgs{Board: b.ID, Title: "Gap", Base: branch})
	require.ErrorIs(t, err, errJoinWhy)
	assert.Contains(t, err.Error(), branch)
	stops := len(e.fx.Stopped())
	_, text, err := addTo(e.a, t, cmd, cardAddArgs{Board: b.ID, Title: "Gap", Epic: epic.ID, Why: "The links are dead."})
	require.NoError(t, err, "automation is off, and the session works on a card of this epic")
	assert.Contains(t, text, "waits for #")
	assert.Equal(t, stateWaitsForCard, e.get(last.ID).State)
	// The session that adds the card ends its own turn.
	testutil.Never(t, func() bool { return len(e.fx.Stopped()) > stops }, quietTime)
	cmd.Caller = "agt_7"
	_, _, err = addTo(e.a, t, cmd, cardAddArgs{Board: b.ID, Title: "Gap", Epic: epic.ID, Why: "I like it."})
	require.ErrorIs(t, err, errAutomationOff)
}

func TestACardThatJoinsTakesBackTheYesOfAcceptAndLand(t *testing.T) {
	for _, approved := range []bool{false, true} {
		e := newPREnv(t)
		epic, one, two, last := e.epicOn("")
		for _, c := range []Card{one, two} {
			e.toFinal(c)
			e.land(e.asksToLand(c))
		}
		e.toFinal(last)
		if approved {
			e.approve(last.ID)
			e.asksToLand(last)
		}
		require.ErrorIs(t, checkRevertable(e.get(one.ID), e.a.store.acceptStarted(testWS, e.get(one.ID))), errRevertShared)
		late, _, err := addTo(e.a, t, userCmd(nil), cardAddArgs{Board: e.b.ID, Title: "Late", Epic: epic.ID})
		require.NoError(t, err)
		got := e.get(last.ID)
		assert.Equal(t, []string{"dev", stateWaitsForCard}, []string{got.Step, got.State})
		assert.Nil(t, got.Landing)
		_, open := e.a.store.waitingGate(testWS, got)
		assert.False(t, open)
		assert.Equal(t, approved, got.YesGone != nil && got.YesGone.Joined && got.YesGone.Card == late.ID)
		assert.False(t, e.mayLand(last, mayLandArgs{Into: "main", Last: true}).OK)
	}
}

func TestACardDoesNotJoinWhileTheEpicLandsOrWhenItIsClosed(t *testing.T) {
	e := newPREnv(t)
	epic, one, _, last := e.epicOn("")
	set := func(id string, fn func(*Card)) {
		_, err := e.a.store.mutateCard(t.Context(), testWS, id, func(c *Card) error { fn(c); return nil })
		require.NoError(t, err)
	}
	refused := func(want error) {
		t.Helper()
		was, lead := len(e.a.store.cardsAll(testWS, "")), e.get(last.ID)
		_, _, err := addTo(e.a, t, userCmd(nil), cardAddArgs{Board: e.b.ID, Title: "Late", Epic: epic.ID})
		require.ErrorIs(t, err, want)
		back := false
		_, err = cardSetCommand(e.a, t.Context(), userCmd(nil), cardSetArgs{Card: one.ID, WontDo: &back})
		require.ErrorIs(t, err, want, "a closed card comes back by the same door")
		assert.Len(t, e.a.store.cardsAll(testWS, ""), was)
		assert.Equal(t, stateWontDo, e.get(one.ID).State)
		now := e.get(last.ID)
		assert.Equal(t, []any{lead.Step, lead.Landing}, []any{now.Step, now.Landing})
	}
	set(one.ID, func(c *Card) { c.State = stateWontDo })
	set(last.ID, func(c *Card) { c.Step, c.Landing = "merge", &Landing{Let: e.clk.now()} })
	refused(errAcceptLands)
	set(epic.ID, func(c *Card) { c.State = stateDone })
	refused(errEpicClosed)
	title := "New name"
	_, err := cardSetCommand(e.a, t.Context(), userCmd(nil), cardSetArgs{Card: one.ID, Title: &title})
	require.NoError(t, err, "an edit that opens nothing does not ask the epic")
	set(epic.ID, func(c *Card) { c.State = stateEpic })
	set(last.ID, func(c *Card) { c.Step, c.State, c.Landing = "qa", stateWorking, nil })
	back := false
	_, err = cardSetCommand(e.a, t.Context(), userCmd(nil), cardSetArgs{Card: one.ID, WontDo: &back})
	require.NoError(t, err)
	assert.Equal(t, "dev", e.get(last.ID).Step)
	_, err = e.a.moveByHand(t.Context(), testWS, moveArgs{Card: epic.ID, Step: "dev"}, "", nil)
	require.ErrorIs(t, err, errEpicMove)
}

func TestACardThatJoinsSendsTheEpicBackFromItsCheck(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsEach, line("a"))
	e.end(e.made(epic, 1)[0], stateDone)
	e.agent(agentWriteArgs{Name: "Ann", Roles: []string{"Analyst"}})
	run, _ := e.checked(epic, 1)
	add := func() Card {
		c, _, err := addTo(e.a, t, userCmd(nil), cardAddArgs{Board: b.ID, Title: "Late", Epic: epic.ID})
		require.NoError(t, err)
		got := e.get(epic.ID)
		assert.Equal(t, stateEpic, got.State)
		_, held := e.a.store.claim(testWS, epic.ID)
		assert.False(t, held)
		for _, r := range e.a.store.requestsOf(testWS, epic.ID) {
			assert.NotNil(t, r.Verdict)
		}
		return c
	}
	late := add()
	e.stops(run)
	e.end(late, stateWontDo)
	run, _ = e.checked(epic, 2)
	require.NoError(t, e.stepDone(run, gapOf(epic.ID, "x")))
	testutil.Eventually(t, func() bool { return len(e.a.store.openMembers(testWS, epic.ID)) == 1 }, waitFor)
	add()
}

func TestACardJoinsOnlyWhereItsWorkGoes(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	people := fakePeople{}
	e.a.folks = people
	watcher := people.add("prs_watch", contract.Boards{All: []string{contract.RightBoardWatch}})
	actor := people.add("prs_act", contract.Boards{All: []string{contract.RightBoardWatch, contract.RightBoardAct}})
	for _, lands := range []string{landsEach, landsBranch} {
		lines := []CutCard{line("a")}
		if lands == landsBranch {
			lines = append(lines, acceptLine)
		}
		epic := e.epic(b, lands, lines...)
		last := e.made(epic, len(lines))[len(lines)-1]
		away := e.titled("Other").ID
		mk := func(title string, set func(*Card)) Card {
			c := e.card(b, "dev", title, time.Now())
			c, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.State = stateBlocked; set(c); return nil })
			require.NoError(t, err)
			return c
		}
		bad := map[string]Card{
			"Its code already started from feat/y": mk("Code", func(c *Card) { c.Base, c.Branch = "feat/y", "factory/9-code" }),
			"It merges into feat/z":                mk("Moves", func(c *Card) { c.Base = "feat/z" }),
			"Analyst still works":                  mk("Draft", func(c *Card) { c.Draft = true }),
			"waits for":                            mk("Ring", func(c *Card) { c.After = []CardWait{{Card: epic.ID, No: epic.Number, Step: "dev", By: userLocal}} }),
			"another board":                        mk("Away", func(c *Card) { c.Board = away }),
		}
		if lands == landsBranch {
			bad["pull request into"] = mk("PR", func(c *Card) { c.PR = &PullRequest{State: "open", Base: "main"} })
		}
		good := mk("Good", func(*Card) {})
		form := func(who *contract.Member) string {
			page, _ := e.drawn(who, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
				r.Params[paramForm] = formAddCard
				return e.a.epicFormScreen(ctx, r)
			}, screenEpicForm, epic.ID)
			return page
		}
		page := form(nil)
		was := e.records()
		for want, c := range bad {
			_, _, err := addTo(e.a, t, userCmd(nil), cardAddArgs{Board: b.ID, Card: c.ID, Epic: epic.ID})
			require.Error(t, err, want)
			assert.Contains(t, capital(err.Error()), want)
			assert.Contains(t, page, strings.Trim(joinJSON(t, capital(err.Error())), `"`))
		}
		assert.Equal(t, was, e.records())
		for _, name := range []string{"feat/y", "feat/z"} {
			assert.NotContains(t, form(&actor), name)
		}
		// The advice of the refusal works: with the branch of the epic set in Edit, the card joins it.
		moved, lead := bad["It merges into feat/z"], e.get(epic.ID)
		if lands == landsBranch {
			lead.Epic.Base = lead.Epic.Branch
		}
		_, err := setBase(&moved, b, lead.Epic.target())
		require.NoError(t, err)
		require.NoError(t, checkJoin(e.get(epic.ID), moved, joinFacts{From: landsIn(moved, b)}))
		assert.Contains(t, form(&actor), actionJoinCard)
		assert.Contains(t, form(&actor), stateAddMode)
		assert.NotContains(t, form(&watcher), actionJoinCard)
		require.Error(t, e.calls(watcher, "factory.card-add", map[string]any{"board": b.ID, "card": good.ID, "epic": epic.ID}))
		assert.Equal(t, was, e.records())

		_, err = e.a.onEpicForm(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenEpicForm, Params: sdui.Params{paramCard: epic.ID}, Action: actionJoinCard, Value: json.RawMessage(joinJSON(t, good.ID))})
		require.NoError(t, err)
		assert.Equal(t, epic.ID, e.get(good.ID).InEpic.ID)
		if lands == landsBranch {
			assert.Len(t, e.get(last.ID).holding(b), 2)
		}
		_, err = e.a.onEpicForm(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenEpicForm, Params: sdui.Params{paramCard: epic.ID}, Action: actionAddCard, Value: json.RawMessage(`{"joinTitle":"Typed","joinText":"More"}`)})
		require.NoError(t, err)
	}
}

func joinJSON(t *testing.T, v any) string {
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

func TestACardThatGetsTheSharedBranchAsItsBaseJoins(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsBranch, line("a"), acceptLine)
	last := e.made(epic, 2)[1]
	branch := e.get(epic.ID).Epic.Branch
	e.fx.Set(func(f *fakeExecutor) { f.Local = []string{"feat/x", branch} })
	waits := func(c Card) bool {
		for _, w := range e.get(last.ID).holding(b) {
			if w.Card == c.ID {
				return true
			}
		}
		return false
	}

	ready := e.card(b, "dev", "Ready", time.Now())
	_, err := cardSetCommand(e.a, t.Context(), userCmd(nil), cardSetArgs{Card: ready.ID, Base: &branch})
	require.NoError(t, err)
	assert.True(t, waits(ready))
	assert.True(t, e.get(ready.ID).landsShared())

	away := e.card(e.titled("Other"), "dev", "Away", time.Now())
	was := e.records()
	_, err = cardSetCommand(e.a, t.Context(), userCmd(nil), cardSetArgs{Card: away.ID, Base: &branch})
	require.ErrorIs(t, err, errJoinBoard)
	_, _, err = addTo(e.a, t, userCmd(nil), cardAddArgs{Board: away.Board, Title: "New", Base: branch})
	require.ErrorIs(t, err, errJoinBoard)
	assert.Equal(t, was, e.records())

	idea := e.card(b, "analyst", "Idea", time.Now())
	e.end(e.a.store.membersOf(testWS, epic.ID)[0], stateWontDo)
	e.agent(agentWriteArgs{Name: "Ann", Roles: []string{"Analyst"}})
	e.a.poke(testWS)
	run := e.starts(1)[0].Run
	e.fx.Set(func(f *fakeExecutor) { f.Callers = map[string]string{"agt_x": run} })
	cmd := agentCmd(nil)
	cmd.Caller = "agt_x"
	write := func(why string) error {
		_, err := cardWriteCommand(e.a, t.Context(), cmd, cardWriteArgs{Card: idea.ID, Base: &branch, Why: why})
		return err
	}
	draft := func(on bool) {
		_, err := e.a.store.mutateCard(t.Context(), testWS, idea.ID, func(c *Card) error { c.Draft = on; return nil })
		require.NoError(t, err)
	}
	require.ErrorIs(t, write(""), errJoinWhy)
	draft(true)
	err = write("It needs search.")
	require.ErrorIs(t, err, errJoinDraft)
	assert.Contains(t, err.Error(), "factory_card_add")
	draft(false)
	assert.Empty(t, e.get(idea.ID).Base)
	require.NoError(t, write("It needs search."))
	assert.True(t, waits(idea))
	assert.Equal(t, "It needs search.", e.get(idea.ID).InEpic.Why)
	cl, _ := e.a.store.claim(testWS, idea.ID)
	assert.Equal(t, run, cl.Run, "the Analyst goes on")
}

func TestARefusalToJoinNamesNoCardOfAHiddenBoardAndNeedsAnEpic(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsEach, line("a"))
	member := e.made(epic, 1)[0]
	hidden := e.card(e.titled("Hidden"), "dev", "Secret", time.Now())
	c := e.card(b, "dev", "Ring", time.Now())
	plain := e.card(b, "dev", "No epic", time.Now())
	based := e.card(b, "dev", "Based", time.Now())
	set := func(id string, change func(*Card)) {
		_, err := e.a.store.mutateCard(t.Context(), testWS, id, func(c *Card) error { c.State = stateBlocked; change(c); return nil })
		require.NoError(t, err)
	}
	set(plain.ID, func(*Card) {})
	set(based.ID, func(c *Card) { c.Base = "feat/x" })
	set(c.ID, func(c *Card) { c.After = []CardWait{{Card: hidden.ID, No: hidden.Number, Step: "dev", By: userLocal}} })
	set(hidden.ID, func(c *Card) { c.After = []CardWait{{Card: epic.ID, No: epic.Number, Step: "dev", By: userLocal}} })
	people := fakePeople{}
	e.a.folks = people
	act := []string{contract.RightBoardWatch, contract.RightBoardAct}
	who := people.add("prs_act", contract.Boards{Of: map[string][]string{b.ID: act}}, contract.RightWorkSee)
	no := "#" + strconv.Itoa(hidden.Number)

	was := e.a.store.cardsAll(testWS, "")
	join := map[string]any{"board": b.ID, "card": c.ID, "epic": epic.ID}
	require.ErrorContains(t, e.calls(people.add("prs_all", contract.Boards{All: act}), cmdid.FactoryCardAdd, join), no)
	for _, err := range []error{
		e.calls(who, cmdid.FactoryCardAdd, join),
		e.calls(who, cmdid.FactoryCardWait, map[string]any{"card": member.ID, "on": []string{c.ID}}),
	} {
		require.ErrorIs(t, err, errRingHidden)
	}
	page, _ := e.drawn(&who, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
		r.Params[paramForm] = formAddCard
		return e.a.epicFormScreen(ctx, r)
	}, screenEpicForm, epic.ID)
	assert.Contains(t, page, capital(errRingHidden.Error()))
	assert.NotContains(t, page, no)

	for _, args := range []cardAddArgs{{Board: b.ID, Epic: plain.ID, Title: "New", Base: "feat/x"}, {Board: b.ID, Epic: plain.ID, Card: based.ID}} {
		_, _, err := addTo(e.a, t, userCmd(nil), args)
		require.ErrorContains(t, err, "this card is not an epic")
	}
	assert.Equal(t, was, e.a.store.cardsAll(testWS, ""))
}
