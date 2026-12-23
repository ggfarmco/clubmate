package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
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
