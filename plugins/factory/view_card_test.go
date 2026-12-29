package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"

	"clubmate/plugins/internal/agentsapi"
)

func TestALatePressNeverAnswersTheNextQuestion(t *testing.T) {
	e := newScreenEnv(t)
	c := e.card(e.board(), "dev", "Login", time.Now())
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.State = stateWorking
		return e.a.store.setClaimLocked(t.Context(), testWS, claim{Card: c.ID, Step: c.Step, Agent: devAgent, Run: "fs_1", Started: true})
	})
	require.NoError(t, err)
	ask := func(request, text string) string {
		form := &Question{Text: text, Fields: []QuestionField{{Key: "q", Kind: questionChoice, Text: text, Other: "custom", Options: []QuestionOption{{Value: "Yes", Label: "Yes"}}}}}
		require.NoError(t, e.a.asks(t.Context(), ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Request: request, Text: text, Form: form}))
		q, ok := e.a.cardQuestion(testWS, c.ID)
		require.True(t, ok)
		return answerField(answerForm(cardPage(c.ID), q.asked()), 0)
	}
	press := func(field string) error {
		_, err := e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenCard, Params: sdui.Params{paramCard: c.ID}, NodeID: field, Action: actionAnswerPick, Value: json.RawMessage(`{"` + field + `":"Yes"}`)})
		return err
	}
	first := ask("rq_1", "Keep the backup?")
	second := ask("rq_2", "Delete the backup?")

	require.ErrorIs(t, press(first), errStaleAnswer)
	assert.Empty(t, e.fx.Answers)
	sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenCard, Params: sdui.Params{paramCard: c.ID}})
	require.NoError(t, err)
	raw, err := sdui.CompileScreen(sc, sdui.AnyRoute, nil)
	require.NoError(t, err)
	live, err := sdui.ReadLive(raw)
	require.NoError(t, err)
	var other sdui.ChoiceOther
	var needs []string
	var formID string
	sdui.ForEnv(live.Tree, sdui.Env{Input: "touch", Idiom: "phone", Width: "compact"}, nil).Walk(func(n sdui.KeyedNode) bool {
		if n.ID == touchPrefix+second {
			require.NoError(t, json.Unmarshal(n.Props["other"], &other))
		}
		if n.Type == "ask" && n.Props["needsAny"] != nil {
			require.NoError(t, json.Unmarshal(n.Props["needsAny"], &needs))
			formID = n.ID
		}
		return true
	})
	require.NotEmpty(t, other.ID)
	require.Contains(t, needs, other.ID)
	value, err := json.Marshal(map[string]string{other.ID: "Keep a copy"})
	require.NoError(t, err)
	_, err = e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenCard, Params: sdui.Params{paramCard: c.ID}, NodeID: formID, Action: actionAnswer, Value: value})
	require.NoError(t, err)
	require.Contains(t, fmt.Sprint(e.fx.Answers), "Keep a copy")
}

func TestAStepThatEndedWithNoResultOpensItsSession(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	at := func(minute int) time.Time { return time.Date(2026, 12, 23, 10, minute, 0, 0, time.UTC) }
	tm := cardTime{Visits: []timeVisit{{Step: "dev", From: at(0), To: at(10)}, {Step: "dev", From: at(20), To: at(30)}}}
	ran := func(id string, from int, pieces ...agentsapi.SpendPiece) spendSession {
		return spendSession{SpendSession: agentsapi.SpendSession{Session: id, Step: "dev", Reports: true, CreatedAt: at(from), Closed: true, Pieces: pieces}, By: devAgent}
	}
	spend := cardSpend(b, Card{}, tm, []spendSession{ran("agt_silent", 1), ran("agt_worked", 21, agentsapi.SpendPiece{From: at(21), At: at(29), USD: 1})}, nil, nil, at(40))

	step := sdui.RouteStep{Visits: make([]sdui.TimeVisit, 2)}
	sessionLinks{shown: "agt_silent"}.linkSessions(&step, spend.heldIn(tm.of("dev")))
	assert.Equal(t, sdui.StepLink{Open: "agt_silent", Selected: true}, step.Visits[0].StepLink)
	assert.Equal(t, sdui.StepLink{Open: "agt_worked"}, step.Visits[1].StepLink)
}
