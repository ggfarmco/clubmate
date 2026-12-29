package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func TestOnlyTheAwayPageActsAndOnlyOnTheRowItShowed(t *testing.T) {
	a := newTestAppOn(t, newMemKV(), time.Now)
	a.exec, a.host = newFakeExecutor(), &fakeHost{}
	c := a.testCard(t, a.testBoard(t), "qa", stateWorking)
	_, err := a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.State, c.Why = stateBlocked, "checks failed twice"
		return nil
	})
	require.NoError(t, err)
	news := a.newsOf(testWS).Entries
	require.Len(t, news, 1)
	rev := news[0].Rev
	act := agentsapi.AwayAct{Card: c.ID, Act: actMoreRounds, Rev: rev}
	for _, tt := range []struct {
		name string
		cmd  pluginsdk.CommandRun
		args agentsapi.AwayAct
		want error
	}{
		{"an agent", pluginsdk.CommandRun{By: testutil.Owner, Via: viaAgents, WorkspaceID: testWS, Agent: true}, act, errAwayDoor},
		{"a session behind the call", pluginsdk.CommandRun{By: testutil.Owner, Via: viaAgents, WorkspaceID: testWS, Caller: "agt_1"}, act, errAwayDoor},
		{"another plugin", pluginsdk.CommandRun{By: testutil.Owner, Via: "cron", WorkspaceID: testWS}, act, errAwayDoor},
		{"an old row", pluginsdk.CommandRun{By: testutil.Owner, Via: viaAgents, WorkspaceID: testWS}, agentsapi.AwayAct{Card: c.ID, Act: actMoreRounds, Rev: "old"}, errNewsStamp},
	} {
		_, err := awayActCommand(a, t.Context(), tt.cmd, tt.args)
		assert.ErrorIs(t, err, tt.want, tt.name)
	}

	_, err = awayActCommand(a, t.Context(), pluginsdk.CommandRun{By: testutil.Owner, Via: viaAgents, WorkspaceID: testWS}, act)
	require.NoError(t, err)
	got, _ := a.store.card(testWS, c.ID)
	assert.Equal(t, stateQueued, got.State)
}
