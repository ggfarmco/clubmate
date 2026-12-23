package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const devAgent Address = "agent:fa_dev"

type prEnv struct {
	*pullEnv
	clk *syncClock
	b   Board
}

func newPREnv(t *testing.T) *prEnv {
	e, clk := newClockEnv(t)
	e.a.prs.againWait = 50 * time.Millisecond
	b := e.board()
	b, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Ends = endsPR; return nil })
	require.NoError(t, err)
	e.developer("Dev")
	return &prEnv{pullEnv: e, clk: clk, b: b}
}

func (e *prEnv) get(id string) Card {
	c, ok := e.a.store.card(testWS, id)
	require.True(e.t, ok)
	return c
}

func (e *prEnv) wait(id, state string) Card {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return e.get(id).State == state }, waitFor)
	return e.get(id)
}

func (e *prEnv) atGate() Card {
	c := e.a.testCard(e.t, e.b, "security", stateWorking)
	c, _, err := e.a.advance(e.t.Context(), testWS, c.ID, "merge", devAgent, "")
	require.NoError(e.t, err)
	return c
}

func (e *prEnv) approve(id string) {
	e.t.Helper()
	args := gateAnswerArgs{Card: id, Verdict: verdictApprove}
	_, err := gateAnswerCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	e.a.poke(testWS)
}

func (e *prEnv) asked(id string) string {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { l := e.get(id).Landing; return l != nil && l.Asked && l.Run != "" }, waitFor)
	return e.get(id).Landing.Run
}

func (e *prEnv) open(id, run string) error {
	args := prOpenArgs{Card: id, Title: "T"}
	cmd := agentCmd(args)
	cmd.Caller = "agt_" + run
	_, err := prOpenCommand(e.a, e.t.Context(), cmd, args)
	return err
}

func (e *prEnv) setBoard(ends string, gate Gate) {
	e.t.Helper()
	b, err := e.a.store.mutateBoard(e.t.Context(), testWS, e.b.ID, Editor{By: userLocal}, func(b *Board) error {
		for i := range b.Steps {
			if isFinal(b.Steps[i]) {
				b.Steps[i].Gate = &gate
			}
		}
		b.Ends = ends
		return nil
	})
	require.NoError(e.t, err)
	e.b = b
}

func TestOnlyTheUserOpensAPullRequest(t *testing.T) {
	after := Gate{Final: true, Decider: userLocal, Fallback: &Fallback{After: time.Hour, To: "model:fable"}}
	notByUser := map[string]func(e *prEnv) Card{
		"the deadline of the fallback passes": func(e *prEnv) Card {
			e.setBoard(endsPR, after)
			c := e.atGate()
			e.clk.advance(2 * time.Hour)
			e.tick()
			return c
		},
		"a deadline from before the switch passes": func(e *prEnv) Card {
			e.setBoard("", after)
			c := e.atGate()
			e.setBoard(endsPR, after)
			e.clk.advance(2 * time.Hour)
			e.tick()
			return c
		},
		"the user is away": func(e *prEnv) Card {
			e.setBoard(endsPR, after)
			c := e.atGate()
			_, err := awayCommand(e.a, e.t.Context(), userCmd(nil), awayArgs{On: new(true)})
			require.NoError(e.t, err)
			e.tick()
			return c
		},
		"the gate has no decider": func(e *prEnv) Card {
			e.setBoard(endsPR, Gate{Final: true})
			return e.atGate()
		},
		"an agent decides": func(e *prEnv) Card {
			e.setBoard("", Gate{Final: true, Decider: "model:fable"})
			c := e.atGate()
			e.tick()
			var r Request
			testutil.Eventually(e.t, func() bool {
				r, _ = e.a.openGateOf(testWS, e.get(c.ID))
				return deciderRunOf(r) != ""
			}, waitFor)
			e.setBoard(endsPR, Gate{Final: true, Decider: "model:fable"})
			args := verdictArgs{Request: r.ID, Verdict: verdictApprove, Notes: "Fine."}
			cmd := agentCmd(args)
			cmd.Caller = "agt_" + deciderRunOf(r)
			_, err := verdictCommand(e.a, e.t.Context(), cmd, args)
			require.NoError(e.t, err)
			return c
		},
	}
	for name, try := range notByUser {
		t.Run(name, func(t *testing.T) {
			e := newPREnv(t)
			c := try(e)
			e.a.poke(testWS)
			testutil.Never(t, func() bool { return len(e.fx.PRsAsked()) > 0 }, quietTime)
			c = e.get(c.ID)
			assert.Equal(t, stateWaitsForApproval, c.State)
			r, ok := e.a.openGateOf(testWS, c)
			require.True(t, ok)
			assert.True(t, isUserAddress(r.To))
			require.Error(t, e.open(c.ID, "run_1"))
		})
	}
	t.Run("only the yes of the user opens it, once, from the asked session", func(t *testing.T) {
		e := newPREnv(t)
		c := e.atGate()
		args := gateAnswerArgs{Card: c.ID, Verdict: verdictApprove}
		_, err := gateAnswerCommand(e.a, t.Context(), agentCmd(args), args)
		require.ErrorIs(t, err, errUserOnlyAnswer)
		e.approve(c.ID)
		run := e.asked(c.ID)
		require.ErrorIs(t, e.open(c.ID, "other"), errPRAgentOnly)

		_, err = moveCommand(e.a, t.Context(), userCmd(nil), moveArgs{Card: c.ID, Step: "dev"})
		require.NoError(t, err)
		require.Error(t, e.open(c.ID, run))
		assert.Empty(t, e.fx.PROpens)

		_, err = moveCommand(e.a, t.Context(), userCmd(nil), moveArgs{Card: c.ID, Step: "merge"})
		require.NoError(t, err)
		e.a.poke(testWS)
		run = e.asked(c.ID)
		land := agentCmd(nil)
		land.Agent, land.Via = false, viaAgents
		out, err := mayLandCommand(e.a, t.Context(), land, mayLandArgs{Card: c.ID, Into: "main"})
		require.NoError(t, err)
		assert.False(t, out.(mayLandReply).OK)

		require.NoError(t, e.open(c.ID, run))
		require.Error(t, e.open(c.ID, run))
		require.Len(t, e.fx.PROpens, 1)
		assert.Equal(t, "github.com/acme/shop", e.fx.PROpens[0].Origin)
		assert.Equal(t, statePullRequest, e.get(c.ID).State)
	})
}
