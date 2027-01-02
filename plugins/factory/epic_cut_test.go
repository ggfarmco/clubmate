package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func cutArgs(card string) stepDoneArgs {
	line := func(key string, after ...string) CutCard {
		return CutCard{Key: key, Title: "Card " + key, Text: "Build " + key + ".", Files: []string{key + ".go"}, Lines: 100, After: after}
	}
	return stepDoneArgs{
		Card: card, Notes: "Too big for one change.", EpicName: "Book catalog", Lands: landsBranch, LandsWhy: "Readers need it whole.", NextStage: "Save the search.",
		Cards: &[]CutCard{line("list"), line("search", "list"), {Key: "land", Title: "Accept and land", Text: "Check the whole.", Last: true}},
	}
}

func (e *pullEnv) stepDone(run string, args stepDoneArgs) error {
	cmd := agentCmd(args)
	cmd.Caller = "agt_" + run
	_, err := stepDoneCommand(e.a, e.t.Context(), cmd, args)
	return err
}

func (e *pullEnv) records() map[string]string {
	e.kv.mu.Lock()
	defer e.kv.mu.Unlock()
	out := map[string]string{}
	for k, v := range e.kv.data {
		out[k] = string(v)
	}
	return out
}

// cutting gives a card whose Analyst works on it now.
func (e *pullEnv) cutting(base string) (Card, string) {
	b := e.board()
	e.agent(agentWriteArgs{Name: "Ann", Roles: []string{"Analyst"}})
	c := e.card(b, "analyst", "Book catalog", e.a.now())
	if base != "" {
		_, err := e.a.store.mutateCard(e.t.Context(), testWS, c.ID, func(c *Card) error { c.Base = base; return nil })
		require.NoError(e.t, err)
	}
	require.NoError(e.t, e.a.pullOnce(e.t.Context(), testWS))
	return e.get(c.ID), e.starts(1)[0].Run
}

func (e *pullEnv) answerCut(c Card, verdict, step, notes string) error {
	r, ok := e.a.store.waitingGate(testWS, e.get(c.ID))
	require.True(e.t, ok)
	args := gateAnswerArgs{Card: c.ID, Request: r.ID, Verdict: verdict, Step: step, Notes: notes}
	_, err := gateAnswerCommand(e.a, e.t.Context(), userCmd(args), args)
	return err
}

func (e *pullEnv) restart() {
	e.a.stopWork()
	e.a = e.start()
}

func TestAListOfCardsWaitsForTheUserAlsoAfterARestart(t *testing.T) {
	e := newPullEnv(t)
	c, run := e.cutting("feat/x")
	short := cutArgs(c.ID)
	*short.Cards = (*short.Cards)[2:]
	before := e.records()
	require.ErrorContains(t, e.stepDone(run, short), "this one has 1")
	assert.Equal(t, before, e.records())
	require.NoError(t, e.stepDone(run, cutArgs(c.ID)))
	e.restart()

	now := e.get(c.ID)
	assert.Equal(t, "analyst", now.Step)
	assert.Equal(t, stateWaitsForApproval, now.State)
	assert.Nil(t, now.Epic)
	assert.Len(t, e.a.store.cardsAll(testWS, ""), 1)
	_, held := e.a.store.claim(testWS, c.ID)
	assert.False(t, held)
	r, ok := e.a.store.waitingGate(testWS, now)
	require.True(t, ok)
	assert.Nil(t, r.Fallback)
	assert.Nil(t, r.Deadline)
	needs := e.a.needList(testWS)
	require.Len(t, needs, 1)
	assert.Equal(t, "Make #1 an epic with 3 cards?", needs[0].Question)

	// An agent can not answer.
	args := gateAnswerArgs{Card: c.ID, Request: r.ID, Verdict: verdictApprove}
	_, err := gateAnswerCommand(e.a, t.Context(), agentCmd(args), args)
	require.ErrorIs(t, err, errUserOnlyAnswer)
	verdict := verdictArgs{Request: r.ID, Verdict: verdictApprove, Notes: "yes"}
	cmd := agentCmd(verdict)
	cmd.Caller = "agt_" + run
	_, err = verdictCommand(e.a, t.Context(), cmd, verdict)
	require.ErrorIs(t, err, errUserGate)
	require.ErrorIs(t, e.answerCut(c, verdictClose, "", ""), errCutAnswer)

	require.NoError(t, e.answerCut(c, verdictRevise, "", "Put the search first."))
	require.NoError(t, e.a.pullOnce(t.Context(), testWS))
	testutil.Eventually(t, func() bool { return len(e.fx.Started())+len(e.fx.Delivered()) == 2 }, waitFor)
	again, _ := e.a.store.claim(testWS, c.ID)
	prompt := ""
	for _, d := range e.fx.Delivered() {
		prompt = d.Text
	}
	assert.Contains(t, prompt, "The user's words: Put the search first.")
	assert.Contains(t, prompt, "- search: Card search · after list")

	require.NoError(t, e.stepDone(again.Run, cutArgs(c.ID)))
	inEpic := func(in *InEpic) {
		_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.InEpic = in; return nil })
		require.NoError(t, err)
	}
	inEpic(&InEpic{ID: "fc_other"})
	before = e.records()
	require.ErrorContains(t, e.answerCut(c, verdictApprove, "", ""), "this card is in epic")
	assert.Equal(t, before, e.records())
	inEpic(nil)
	require.NoError(t, e.answerCut(c, verdictApprove, "", ""))
	made := e.get(c.ID)
	require.NotNil(t, made.Epic)
	assert.Equal(t, stateEpic, made.State)
	assert.Equal(t, "feat/x", made.Epic.Base)
	assert.Equal(t, "Save the search.", made.Epic.Next)
	assert.Len(t, made.Epic.Cards, 3)
}

func TestAnApprovalOfAListIsForTheBranchThatThePageShowed(t *testing.T) {
	for name, move := range map[string]func(*pullEnv, Card){
		"card": func(e *pullEnv, c Card) {
			e.fx.Set(func(f *fakeExecutor) { f.Local = []string{"feat/new"} })
			args := cardSetArgs{Card: c.ID, Base: new("feat/new")}
			_, err := cardSetCommand(e.a, e.t.Context(), userCmd(args), args)
			require.NoError(e.t, err)
		},
		"board": func(e *pullEnv, c Card) {
			_, err := e.a.store.mutateBoard(e.t.Context(), testWS, c.Board, Editor{By: userLocal}, func(b *Board) error { b.Base = "feat/new"; return nil })
			require.NoError(e.t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPullEnv(t)
			c, run := e.cutting("")
			require.NoError(t, e.stepDone(run, cutArgs(c.ID)))
			r, ok := e.a.store.waitingGate(testWS, e.get(c.ID))
			require.True(t, ok)
			read := decisionArgs{Card: c.ID, Request: r.ID}
			decide := func() agentsapi.DecisionEnd {
				out, err := decisionCommand(e.a, t.Context(), userCmd(read), read)
				require.NoError(t, err)
				return *out.(agentsapi.Decision).End
			}
			page := func() (string, string) {
				s, err := e.a.cardScene(t.Context(), testWS, screenGate, sdui.Params{paramCard: c.ID, "request": r.ID}, "")
				require.NoError(t, err)
				raw, err := json.Marshal(s.cardView(t.Context(), testWS, c.ID, true))
				require.NoError(t, err)
				return string(raw), s.visit.seen
			}
			answer := func(seen, shown string) error {
				args := gateAnswerArgs{Card: c.ID, Request: r.ID, Verdict: verdictApprove, Seen: seen, Shown: shown}
				_, err := gateAnswerCommand(e.a, t.Context(), userCmd(args), args)
				return err
			}
			_, seen := page()
			shown := decide().Shown
			move(e, c)

			before := e.get(c.ID)
			require.ErrorIs(t, answer(seen, ""), errGateChanged)
			require.ErrorIs(t, answer("", shown), errGateChanged)
			require.ErrorContains(t, answer("", ""), "feat/new")
			assert.Equal(t, before, e.get(c.ID))
			still, ok := e.a.store.waitingGate(testWS, before)
			require.True(t, ok)
			assert.Equal(t, r, still)
			text, _ := page()
			assert.Contains(t, text, "→ feat/new")
			assert.Contains(t, decide().Lines[0].Text, "→ feat/new")
			require.NoError(t, answer("", decide().Shown))
			assert.Equal(t, "feat/new", e.get(c.ID).Epic.Base)
		})
	}
}
