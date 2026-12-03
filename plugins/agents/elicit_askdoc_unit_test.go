package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/docrender"
	"clubmate/plugins/agents/acp"
)

const storeCardParams = `{"mode":"form","message":"Which store?","requestedSchema":{"type":"object","properties":{"question_0":{"type":"string","title":"Store","oneOf":[{"const":"Postgres","title":"Postgres"}]}}}}`

func TestCardPickWithOtherTextKeepsBothInASingleQuestion(t *testing.T) {
	t.Parallel()
	q := docrender.AskQuestion{ID: "store", Kind: askSingle, Options: []docrender.AskOption{{Label: "Postgres"}}}
	d := &askDocState{State: askWaiting, Doc: docrender.AskDoc{Questions: []docrender.AskQuestion{q}}, Answers: map[string]askAnswer{}}

	for _, ev := range askPickEvents(q, cardPick{Labels: []string{"Postgres"}, Other: "only v16"}) {
		ev.Q = q.ID
		require.NoError(t, d.change(ev))
	}

	got := d.Answers[q.ID]
	assert.Equal(t, []string{"1"}, got.Picks)
	assert.Equal(t, "only v16", got.Note)
}

func TestAskAgainPressedAgainWhileItIsSentQueuesOnePrompt(t *testing.T) {
	t.Parallel()
	a := &app{}
	s := newSession(record{ID: "agt_1"}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	s.mu.Lock()
	s.recordLocked(actorClubmate, kindElicitation, elicitationPayload{ID: "elicitation-1", Params: json.RawMessage(storeCardParams)})
	s.recordLocked(actorUser, kindElicitationPress, elicitationPress{Request: "elicitation-1"})
	s.running, s.turn = true, 2
	s.mu.Unlock()
	raced := false
	var second error
	s.changed = func(string, bool) {
		if !raced {
			raced = true
			second = a.askAgain(s, "elicitation-1")
		}
	}

	require.NoError(t, a.askAgain(s, "elicitation-1"))

	assert.ErrorIs(t, second, errAskDocNotNow)
	assert.Len(t, s.queue, 1)
}

func TestCardAnswersTheSessionCannotTakeLeaveANotice(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "agt_1", Status: statusClosed}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	perm := &pendingPermission{reply: make(chan acp.PermissionOutcome, 1), elicit: make(chan acp.ElicitationResponse, 1)}
	perm.elicit <- acp.ElicitationResponse{Action: acp.ElicitationAccept}

	(&app{}).awaitHere(s, "elicitation-1", perm, elicitation{Message: "Which store?"})

	require.NotEmpty(t, s.entries)
	assert.Contains(t, string(s.entries[len(s.entries)-1].Notice), askHereNotSent)
}

func TestRestoredHereCardSettlesToTheLastTurnsStatus(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{statusDone, statusError, statusDone}, []string{
		hereRestoredPrior(turnInfo{Ended: true}),
		hereRestoredPrior(turnInfo{Ended: true, failed: true, StopReason: "end_turn"}),
		hereRestoredPrior(turnInfo{Ended: true, failed: true, StopReason: acp.StopCancelled}),
	})
}
