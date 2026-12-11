package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/acp"
)

const storeCardParams = `{"mode":"form","message":"Which store?","requestedSchema":{"type":"object","properties":{"question_0":{"type":"string","title":"Store","oneOf":[{"const":"Postgres","title":"Postgres"}]}}}}`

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

func TestRestoredHereCardSettlesToTheLastTurnsStatus(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{statusDone, statusError, statusDone}, []string{
		hereRestoredPrior(turnInfo{Ended: true}),
		hereRestoredPrior(turnInfo{Ended: true, failed: true, StopReason: "end_turn"}),
		hereRestoredPrior(turnInfo{Ended: true, failed: true, StopReason: acp.StopCancelled}),
	})
}
