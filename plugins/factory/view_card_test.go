package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
		form := &Question{Text: text, Fields: []QuestionField{{Key: "q", Kind: questionChoice, Text: text, Options: []QuestionOption{{Value: "Yes", Label: "Yes"}}}}}
		require.NoError(t, e.a.asks(t.Context(), ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Request: request, Text: text, Form: form}))
		q, ok := e.a.cardQuestion(testWS, c.ID)
		require.True(t, ok)
		return answerField(answerForm(cardPage(c.ID), q.asked()), 0)
	}
	press := func(field string) error {
		_, err := e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(cardPage(c.ID)), NodeID: field, Action: actionAnswerPick, Value: json.RawMessage(`{"` + field + `":"Yes"}`)})
		return err
	}
	first := ask("rq_1", "Keep the backup?")
	second := ask("rq_2", "Delete the backup?")

	require.ErrorIs(t, press(first), errStaleAnswer)
	assert.Empty(t, e.fx.Answers)
	require.NoError(t, press(second))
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
