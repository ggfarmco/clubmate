package main

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

// epicOn makes an epic with a shared branch, two cards and Accept and land on a board whose final gate asks the user and whose list has a path and a label.
func (e *prEnv) epicOn(ends string) (epic, one, two, last Card) {
	e.t.Helper()
	e.setBoard(ends, Gate{Final: true, Decider: userLocal})
	b, err := e.a.store.mutateBoard(e.t.Context(), testWS, e.b.ID, Editor{By: userLocal}, func(b *Board) error {
		b.Risk = []RiskRule{{Path: "secrets/", Label: "keys"}, {Label: "design"}}
		return nil
	})
	require.NoError(e.t, err)
	e.b = b
	add := func(title string, set func(*Card)) Card {
		c := Card{Board: b.ID, Title: title, Step: "security", State: stateWorking, Requester: userLocal, BroughtBy: userLocal}
		set(&c)
		c, err := e.a.store.addCard(e.t.Context(), testWS, c)
		require.NoError(e.t, err)
		return c
	}
	epic = add("Book catalog", func(c *Card) {
		c.State, c.Epic = stateEpic, &Epic{Name: "Books", Lands: landsBranch, Branch: "epic/1-books", Base: "main", BranchReady: true}
	})
	member := func(title, branch string, last bool) Card {
		return add(title, func(c *Card) { enterEpic(c, epic, InEpic{Last: last}); c.Branch = branch })
	}
	return epic, member("List", "factory/2-list", false), member("Search", "factory/3-search", false), member("Accept and land", "factory/4-accept", true)
}

func (e *prEnv) toFinal(c Card) Card {
	e.t.Helper()
	_, _, err := e.a.advance(e.t.Context(), testWS, c.ID, "merge", devAgent, "")
	require.NoError(e.t, err)
	return e.get(c.ID)
}

func (e *prEnv) mayLand(c Card, args mayLandArgs) mayLandReply {
	e.t.Helper()
	args.Card = c.ID
	cmd := userCmd(args)
	cmd.Agent, cmd.Via = false, viaAgents
	out, err := mayLandCommand(e.a, e.t.Context(), cmd, args)
	require.NoError(e.t, err)
	return out.(mayLandReply)
}

func (e *prEnv) asksToLand(c Card) Card {
	e.t.Helper()
	e.a.poke(testWS)
	testutil.Eventually(e.t, func() bool { l := e.get(c.ID).Landing; return l != nil && l.Asked }, waitFor)
	return e.get(c.ID)
}

func (e *prEnv) land(c Card) {
	e.t.Helper()
	require.NoError(e.t, e.a.landed(e.t.Context(), ExecEvent{Kind: execLanded, Workspace: testWS, Card: c.ID, Commit: "1f0c2ab00aa", At: e.clk.now().Add(time.Second)}))
	require.Equal(e.t, stateDone, e.get(c.ID).State)
}

func TestOnlyAcceptAndLandAsksTheUser(t *testing.T) {
	for _, ends := range []string{"", endsPR} {
		t.Run("ends "+ends, func(t *testing.T) {
			e := newPREnv(t)
			epic, one, two, last := e.epicOn(ends)
			_, err := e.a.store.mutateCard(t.Context(), testWS, one.ID, func(c *Card) error { c.Conditions = []string{"Design", "map-change"}; return nil })
			require.NoError(t, err)

			for _, c := range []Card{one, two} {
				e.toFinal(c)
				c = e.asksToLand(c)
				assert.Empty(t, e.a.store.requestsOf(testWS, c.ID))
				assert.Empty(t, c.Landing.Ends)
				for _, ask := range []mayLandArgs{{}, {Last: true}} {
					ask.Into, ask.Files = epic.Epic.Branch, []string{"secrets/key.go"}
					assert.Equal(t, mayLandReply{OK: true}, e.mayLand(c, ask))
					ask.Files, ask.Unread = nil, true
					assert.Equal(t, mayLandReply{OK: true}, e.mayLand(c, ask))
					ask.Into = "main"
					assert.Contains(t, e.mayLand(c, ask).Text, "lands in epic/1-books")
				}
				assert.Zero(t, e.get(c.ID).Landing.Let)
				e.land(c)
			}
			assert.Equal(t, []string{"design"}, e.get(last.ID).Conditions)
			e.fx.set(func(f *fakeExecutor) {
				require.Len(t, f.Lands, 2)
				assert.Contains(t, f.Lands[1], ">epic/1-books")
			})

			last = e.toFinal(last)
			assert.Equal(t, stateWaitsForApproval, last.State)
			h := holdOf(e.b, last)
			assert.Equal(t, map[string]string{"": holdLabel, endsPR: holdPR}[ends], h.Kind)
			assert.Equal(t, e.openGateTo(last), userLocal)
		})
	}
}

func (e *prEnv) openGateTo(c Card) Address {
	r, ok := e.a.store.waitingGate(testWS, c)
	require.True(e.t, ok)
	return r.To
}

func TestAcceptAndLandWaitsForTheWholeEpic(t *testing.T) {
	e := newPREnv(t)
	epic, one, two, last := e.epicOn("")
	e.fx.Unmerged = map[string]bool{}
	for _, c := range []Card{one, two} {
		e.toFinal(c)
		e.land(e.asksToLand(c))
	}
	e.toFinal(last)
	e.approve(last.ID)
	last = e.asksToLand(last)
	e.fx.set(func(f *fakeExecutor) { assert.Contains(t, f.Starts[len(f.Starts)-1].Prompt, "git merge epic/1-books") })
	into := mayLandArgs{Into: "main", Last: true}
	let := func() time.Time { return e.get(last.ID).Landing.Let }

	e.fx.set(func(f *fakeExecutor) { f.Unmerged[last.ID] = true })
	assert.Contains(t, e.mayLand(last, into).Text, "merge epic/1-books into your branch first")
	e.fx.set(func(f *fakeExecutor) { f.Unmerged[last.ID], f.MergedErr = false, errors.New("slow") })
	assert.Contains(t, e.mayLand(last, into).Text, "could not check")
	assert.Equal(t, mayLandReply{OK: true}, e.mayLand(last, mayLandArgs{Into: last.Branch, Last: true}))
	e.fx.set(func(f *fakeExecutor) { f.MergedErr = nil })
	for _, base := range []string{"main", ""} {
		_, err := e.a.store.mutateCard(t.Context(), testWS, last.ID, func(c *Card) error { c.Base = base; return nil })
		require.NoError(t, err)
		assert.Contains(t, e.mayLand(last, mayLandArgs{Into: epic.Epic.Branch, Last: true}).Text, "Call git_land with into main", base)
	}
	assert.Zero(t, let())

	ok := mayLandReply{OK: true}
	assert.Equal(t, ok, e.mayLand(last, mayLandArgs{Into: "main"}))
	assert.Zero(t, let(), "the first question leaves no mark")
	assert.Equal(t, ok, e.mayLand(last, into))
	assert.NotZero(t, let())
	_, err := acceptMove(acceptFacts{Card: e.get(last.ID), Code: "dev"})
	require.ErrorIs(t, err, errAcceptLands)
	assert.Equal(t, ok, e.mayLand(last, mayLandArgs{Into: "main"}))
	assert.Zero(t, let(), "a new try takes the mark off")

	e.mayLand(last, into)
	e.fx.Push(ExecEvent{Kind: execLandRefused, Workspace: testWS, Card: last.ID, Run: "fs_x", Text: "hook"})
	testutil.Eventually(t, func() bool { l := e.get(last.ID).Landing; return l.Refused == 1 && l.Let.IsZero() }, waitFor)

	e.asksToLand(last)
	e.mayLand(last, into)
	e.a.stopWork()
	late, err := e.a.store.addCard(t.Context(), testWS, Card{Board: e.b.ID, Title: "Late", Step: "dev", State: stateQueued, Requester: userLocal, InEpic: &InEpic{ID: epic.ID, Shared: true}})
	require.NoError(t, err)
	assert.Contains(t, e.mayLand(last, into).Text, "card #5 of this epic is still open", "before a pass writes the wait")
	assert.Zero(t, let())
	_, err = e.a.store.mutateCard(t.Context(), testWS, late.ID, func(c *Card) error { c.State = stateDone; return nil })
	require.NoError(t, err)
	assert.Equal(t, ok, e.mayLand(last, into))
	e.a = newTestAppOn(t, e.kv, e.clk.now)
	e.a.wire(e.fx, e.host)
	t.Cleanup(e.a.stopWork)
	e.a.startLoop()
	require.NoError(t, e.a.landPass(t.Context(), testWS))
	assert.NotZero(t, let(), "the commit can still follow")
	e.clk.advance(letLimit)
	require.NoError(t, e.a.landPass(t.Context(), testWS))
	assert.Zero(t, let())

	e.mayLand(last, into)
	require.NoError(t, e.a.landFailed(t.Context(), ExecEvent{Kind: execFailed, Workspace: testWS, Card: last.ID, Text: "closed"}))
	assert.Zero(t, let())
	assert.Equal(t, stateBlocked, e.get(last.ID).State)
}
