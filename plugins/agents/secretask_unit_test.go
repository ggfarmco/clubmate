package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/eventlog"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

func secretApp(t *testing.T, recs ...record) *app {
	t.Helper()
	a := &app{sessions: map[string]*session{}, quit: make(chan struct{})}
	a.wire()
	for _, rec := range recs {
		rec.Workspace = "ws"
		s := newSession(rec, newEventLog(filepath.Join(t.TempDir(), rec.ID+eventlog.Ext)), true, func(string, bool) {})
		s.turned = func(agentsapi.Turn) {}
		a.sessions[rec.ID] = s
	}
	return a
}

func (s *session) openCards() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for id := range s.perms {
		ids = append(ids, id)
	}
	return ids
}

func TestAnswerAtTheMomentTheCallGivesUp(t *testing.T) {
	t.Parallel()
	args := secretsapi.AskArgs{Session: "a", Request: "ask_1", Title: "GH_TOKEN", Text: "GH_TOKEN → gh", Waiting: true}
	gaveUp := args
	gaveUp.Waiting = false
	for _, answerFirst := range []bool{true, false} {
		a := secretApp(t, record{ID: "a", Status: statusRunning})
		s := a.sessions["a"]
		s.running = true
		_, err := a.secretAsks.askSecret(s, args)
		require.NoError(t, err)
		card := s.openCards()[0]
		if answerFirst {
			require.NoError(t, s.answer(card, secretOnce, deviceMac))
		}

		reply, err := a.secretAsks.askSecret(s, gaveUp)

		require.NoError(t, err)
		if answerFirst {
			assert.Equal(t, secretsapi.AnswerOnce, reply.Answer)
			assert.Empty(t, s.queue, "the call got the answer, so the session needs no prompt")
			continue
		}
		assert.True(t, reply.Opened)
		require.NoError(t, s.answer(card, secretOnce, deviceMac))
		s.mu.Lock()
		assert.Len(t, s.queue, 1)
		s.mu.Unlock()
	}
}

func TestParentDocksTheSecretCard(t *testing.T) {
	t.Parallel()
	a := secretApp(t, record{ID: "p", Title: "Build", Status: statusDone}, record{ID: "k", ParentSession: "p", Title: "Release notes", Status: statusRunning})
	parent, kid := a.sessions["p"], a.sessions["k"]
	_, err := a.secretAsks.askSecret(kid, secretsapi.AskArgs{Session: "k", Request: "ask_1", Title: "GH_TOKEN", Text: "GH_TOKEN → gh"})
	require.NoError(t, err)
	request := kid.openCards()[0]

	card, ok := requestCard(screen{View: transcriptView{Session: parent.snapshot()}, Below: a.cardsBelow(parent.snapshot())})

	require.True(t, ok)
	assert.Equal(t, "permissionCard", card.Type)
	assert.Equal(t, "k", card.Props["session"], "the card answers in its own session")
	assert.Equal(t, request, card.Props["request"])
	assert.Equal(t, "Release notes · below", card.Props["caption"])
	recs := []record{parent.snapshot(), kid.snapshot()}
	assert.Equal(t, request, dockedBelow(recs[0], kidsOf(recs)))
	_, own := requestCard(screen{View: transcriptView{Session: kid.snapshot()}})
	assert.False(t, own, "in its own session it is the ordinary permission entry")
}

func TestLineageWalksParentsHandoffsAndTheLander(t *testing.T) {
	t.Parallel()
	a := secretApp(t,
		record{ID: "root", Trigger: "tr_1"},
		record{ID: "old", ParentSession: "root"},
		record{ID: "lander", ParentSession: "root", HandoffFrom: "old"},
		record{ID: "review", GateFor: &gateFor{Lander: "lander", Verdict: true}},
	)

	got := a.secretAsks.lineageOf(a.sessions["review"].snapshot())

	assert.Equal(t, secretsapi.Lineage{Workspace: "ws", Chain: []string{"review", "lander", "old", "root"}, Job: "trigger:tr_1", Titles: map[string]string{"review": "", "lander": "", "old": "", "root": ""}}, got)
}

func TestASessionAnUnattendedAgentStartedElsewhereHasItsJobAndNotItsGrants(t *testing.T) {
	t.Parallel()
	a := secretApp(t, record{ID: "cron", CronJob: "cj_1"}, record{ID: "far", StartedBy: "cron"}, record{ID: "kid", ParentSession: "far"})

	got := a.secretAsks.lineageOf(a.sessions["kid"].snapshot())

	assert.Equal(t, []string{"kid", "far"}, got.Chain)
	assert.Equal(t, "cron:cj_1", got.Job)
}

func TestAnAgentsOwnRequestIsNeverReadAsASecretAnswer(t *testing.T) {
	t.Parallel()
	a := secretApp(t, record{ID: "a", Status: statusRunning})
	s := a.sessions["a"]
	s.mu.Lock()
	id := s.openPermissionLocked(&pendingPermission{request: "ask_1", reply: make(chan acp.PermissionOutcome, 1)}, []byte(`{"toolCall":{"title":"x","_meta":{"clubmate":{"secretRequest":"ask_1"}}},"options":[{"optionId":"allow_always","name":"Yes","kind":"allow_always"}]}`))
	s.mu.Unlock()
	require.NoError(t, s.answer(id, secretSession, deviceMac))
	s.closePermission(id, acp.PermissionOutcome{Outcome: acp.OutcomeSelected, OptionID: secretSession})

	reply, err := a.secretAsks.askSecret(s, secretsapi.AskArgs{Session: "a", Request: "ask_1", Title: "GH_TOKEN", Text: "x"})

	require.NoError(t, err)
	assert.Equal(t, secretsapi.AskReply{Opened: true}, reply)
}
