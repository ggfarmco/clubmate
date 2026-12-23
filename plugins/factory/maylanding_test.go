package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

const opusModel Address = "model:claude/opus"

func (e *pullEnv) finalGate(g Gate) Board {
	b := e.board()
	b, err := e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, func(b *Board) error {
		for i, s := range b.Steps {
			if s.ID == "merge" {
				g.Final = true
				b.Steps[i].Gate = g.clone()
			}
		}
		return nil
	})
	require.NoError(e.t, err)
	return b
}

func (e *pullEnv) mergeGate(after time.Duration, to Address) Board {
	g := Gate{Decider: userLocal}
	if to != "" {
		g.Fallback = &Fallback{After: after, To: to}
	}
	return e.finalGate(g)
}

func (e *pullEnv) toMerge(b Board, title string) Card {
	c, err := e.a.store.addCard(e.t.Context(), testWS, Card{Board: b.ID, Title: title, Step: "security", State: stateBlocked, Branch: "factory/1-ship", Requester: userLocal, BroughtBy: userLocal})
	require.NoError(e.t, err)
	require.NoError(e.t, e.a.rememberRun(e.t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: devAgent}))
	c, _, err = e.a.advance(e.t.Context(), testWS, c.ID, "merge", devAgent, "")
	require.NoError(e.t, err)
	return c
}

func (e *pullEnv) openRequests(card string) []Request {
	var out []Request
	for _, r := range e.a.store.requestsOf(testWS, card) {
		if r.Verdict == nil {
			out = append(out, r)
		}
	}
	return out
}

func (e *pullEnv) fallbackSays(c Card, verdict, step string) {
	e.t.Helper()
	open := e.openRequests(c.ID)
	require.Len(e.t, open, 1)
	_, err := e.a.settle(e.t.Context(), testWS, c.ID, func(Card) (Request, error) {
		r, _ := e.a.store.request(testWS, open[0].ID)
		r.To = opusModel
		return r, nil
	}, func(r Request) Verdict {
		return Verdict{Kind: verdict, To: step, Notes: "fine", By: opusModel, At: e.a.now(), ByFallback: true}
	})
	require.NoError(e.t, err)
}

func (e *pullEnv) giveBack(card string) (gateReply, error) {
	args := cardArgs{Card: card}
	out, err := giveBackCommand(e.a, e.t.Context(), userCmd(args), args)
	if err != nil {
		return gateReply{}, err
	}
	return out.(gateReply), nil
}

func (e *pullEnv) mayLand(args mayLandArgs) mayLandReply {
	e.t.Helper()
	cmd := userCmd(args)
	cmd.Via = viaAgents
	out, err := mayLandCommand(e.a, e.t.Context(), cmd, args)
	require.NoError(e.t, err)
	return out.(mayLandReply)
}

func (e *pullEnv) landNow() {
	require.NoError(e.t, e.a.landPass(e.t.Context(), testWS))
}

func TestGiveBackStopsTheLanding(t *testing.T) {
	e, clk := newStillEnv(t)
	c := e.toMerge(e.mergeGate(time.Hour, opusModel), "Ship")
	e.fallbackSays(c, verdictApprove, "")

	_, err := e.giveBack(c.ID)
	require.NoError(t, err)
	e.landNow()

	assert.Empty(t, e.fx.landed())
	got := e.cardNow(c.ID)
	assert.Equal(t, stateWaitsForApproval, got.State)
	assert.False(t, got.Marks.DecidedForYou)
	no := e.mayLand(mayLandArgs{Card: c.ID, Into: "main"})
	assert.False(t, no.OK)
	assert.NotEmpty(t, no.Text)
	open := e.openRequests(c.ID)
	require.Len(t, open, 1)
	assert.Equal(t, userLocal, open[0].To)
	assert.Equal(t, noFallbackTakenBack, open[0].NoFallback)
	clk.advance(3 * time.Hour)
	due, err := e.a.dueRequests(t.Context(), testWS, clk.now(), true, false)
	require.NoError(t, err)
	assert.Empty(t, due)

	_, err = e.a.answer(t, c.ID, verdictApprove, "", "")
	require.NoError(t, err)
	e.landNow()
	assert.Equal(t, []string{"fs_dev>main"}, e.fx.landed())
	assert.True(t, e.mayLand(mayLandArgs{Card: c.ID, Into: "main"}).OK)
}

func TestGiveBackAfterTheCommitIsRefused(t *testing.T) {
	e, _ := newStillEnv(t)
	c := e.toMerge(e.mergeGate(time.Hour, opusModel), "Ship")
	e.fallbackSays(c, verdictApprove, "")
	require.NoError(t, e.a.landed(t.Context(), ExecEvent{Workspace: testWS, Card: c.ID, Run: "fs_dev", Commit: "abc123def4567890"}))
	before := e.a.store.requestsOf(testWS, c.ID)

	_, err := e.giveBack(c.ID)

	require.ErrorContains(t, err, "the card landed: revert it")
	assert.Equal(t, before, e.a.store.requestsOf(testWS, c.ID))
}

func TestACommitThatWinsOverAGiveBack(t *testing.T) {
	e, _ := newStillEnv(t)
	c := e.toMerge(e.mergeGate(time.Hour, opusModel), "Ship")
	e.fallbackSays(c, verdictApprove, "")
	_, err := e.giveBack(c.ID)
	require.NoError(t, err)

	require.NoError(t, e.a.landed(t.Context(), ExecEvent{Workspace: testWS, Card: c.ID, Run: "fs_dev", Commit: "abc123def4567890"}))

	assert.Equal(t, stateDone, e.cardNow(c.ID).State)
	assert.Empty(t, e.openRequests(c.ID))
	old, ok := e.a.lastByFallback(testWS, c.ID, func(Request) bool { return true })
	require.True(t, ok)
	assert.False(t, old.GivenBack)
	assert.False(t, old.Read)
}

func TestGiveBackOfASendBackKeepsTheWorkGoing(t *testing.T) {
	e, _ := newStillEnv(t)
	b := e.mergeGate(time.Hour, opusModel)
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		b.Moves = append(b.Moves, Move{From: "merge", To: "dev", Back: true, Cap: 3})
		return nil
	})
	require.NoError(t, err)
	c := e.toMerge(b, "Ship")
	e.fallbackSays(c, verdictSendBack, "dev")

	reply, err := e.giveBack(c.ID)

	require.NoError(t, err)
	assert.True(t, reply.Request.GivenBack)
	assert.Empty(t, reply.Request.NoFallback)
	assert.Equal(t, "dev", e.cardNow(c.ID).Step)
}

func TestMayLand(t *testing.T) {
	into := func(branch string) mayLandArgs { return mayLandArgs{Into: branch} }
	set := func(step, state string, l *Landing) func(*Card) {
		return func(c *Card) { c.Step, c.State, c.Landing = step, state, l }
	}
	tests := []struct {
		name string
		args mayLandArgs
		card func(*Card)
		want bool
	}{
		{"its own branch", into("factory/1-ship"), set("dev", stateBlocked, nil), true},
		{"main with another base and no yes", into("main"), set("merge", stateWaitsForApproval, nil), false},
		{"no branch and no target", into(""), func(c *Card) { c.Branch = ""; set("merge", stateWaitsForApproval, nil)(c) }, false},
		{"before the gate", into("trunk"), set("security", stateBlocked, nil), false},
		{"sent back to dev", into("trunk"), set("dev", stateBlocked, &Landing{Go: true, ByUser: true}), false},
		{"the user's yes", into("trunk"), set("merge", stateWorking, &Landing{Go: true, Asked: true, ByUser: true}), true},
		{"a fallback's yes", into("trunk"), set("merge", stateWorking, &Landing{Go: true, Asked: true}), true},
		{"done", into("trunk"), set("done", stateDone, &Landing{Commit: "abc"}), false},
		{"won't do", into("trunk"), set("merge", stateWontDo, &Landing{Go: true, ByUser: true}), false},
		{"a revert the user asked for", mayLandArgs{Card: revertSuffix, Into: "trunk"}, set("done", stateDone, &Landing{Commit: "abc", Reverted: true}), true},
		{"a revert nobody asked for", mayLandArgs{Card: revertSuffix, Into: "trunk"}, set("done", stateDone, &Landing{Commit: "abc"}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newTestApp(t)
			e := &pullEnv{t: t, a: a}
			b := e.mergeGate(time.Hour, opusModel)
			_, err := a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error { b.Base = "trunk"; return nil })
			require.NoError(t, err)
			c := a.testCard(t, b, "merge", stateBlocked)
			_, err = a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
				c.Branch = "factory/1-ship"
				tt.card(c)
				return nil
			})
			require.NoError(t, err)
			tt.args.Card = c.ID + tt.args.Card

			got := e.mayLand(tt.args)

			assert.Equal(t, tt.want, got.OK, got.Text)
			assert.Equal(t, tt.want, got.Text == "")
		})
	}
}

func TestOnlyTheAgentsPluginAsksMayLand(t *testing.T) {
	a := newTestApp(t)
	args := mayLandArgs{Card: "fc_1", Into: "main"}
	byAgent := agentCmd(args)
	byAgent.Via = viaAgents
	for _, cmd := range []pluginsdk.CommandRun{userCmd(args), agentCmd(args), byAgent} {
		_, err := mayLandCommand(a, t.Context(), cmd, args)
		assert.ErrorIs(t, err, errAgentsOnly)
	}
}

func TestDeciderFailedGetsNoFallback(t *testing.T) {
	e, clk := newStillEnv(t)
	c := e.toMerge(e.mergeGate(time.Hour, opusModel), "Ship")
	clk.advance(61 * time.Minute)
	due, err := e.a.dueRequests(t.Context(), testWS, clk.now(), false, false)
	require.NoError(t, err)
	require.Len(t, due, 1)

	e.a.toUser(t.Context(), testWS, c.ID, due[0].ID, markNoAnswer+whyDeciderEnded)

	open := e.openRequests(c.ID)
	require.Len(t, open, 1)
	assert.Equal(t, noFallbackFailed, open[0].NoFallback)
	due, err = e.a.dueRequests(t.Context(), testWS, clk.now().Add(24*time.Hour), true, false)
	require.NoError(t, err)
	assert.Empty(t, due)
}

func TestLandingFlagsSurviveARestart(t *testing.T) {
	e, _ := newStillEnv(t)
	b := e.mergeGate(time.Hour, opusModel)
	taken, mine := e.toMerge(b, "Taken back"), e.toMerge(b, "Mine")
	e.fallbackSays(taken, verdictApprove, "")
	_, err := e.giveBack(taken.ID)
	require.NoError(t, err)
	_, err = e.a.answer(t, mine.ID, verdictApprove, "", "")
	require.NoError(t, err)

	e.restart()

	assert.Equal(t, noFallbackTakenBack, e.openRequests(taken.ID)[0].NoFallback)
	assert.True(t, e.cardNow(mine.ID).Landing.ByUser)
}
