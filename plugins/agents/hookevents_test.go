package main_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

func startedEvents(t *testing.T, events []bus.Event) []agentsapi.SessionStarted {
	t.Helper()
	out := make([]agentsapi.SessionStarted, 0, len(events))
	for _, e := range events {
		var ev agentsapi.SessionStarted
		require.NoError(t, json.Unmarshal(e.Payload, &ev))
		out = append(out, ev)
	}
	return out
}

func TestNewSessionPublishesStarted(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)

	events := testutil.WaitEvents(t, f.h.Bus, agentsapi.TopicSessionStarted, func(e []bus.Event) bool { return len(e) == 1 })
	got := startedEvents(t, events)[0]
	assert.Equal(t, workspace, got.Workspace)
	assert.Equal(t, session, got.Session)
	assert.NotEmpty(t, got.Worktree)
	assert.True(t, got.ByUser)

	f.restartPlugin(t, workspace)
	testutil.Never(t, func() bool {
		all, err := f.h.Bus.Read(t.Context(), agentsapi.TopicSessionStarted, 0, 10)
		return err != nil || len(all) != 1
	}, testutil.Timeout(time.Second))
}

func TestTurnEventCarriesWorktree(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "hi")

	turns := f.waitTurns(t, session, func(turns []agentsapi.Turn) bool { return len(turns) == 1 })
	assert.Equal(t, f.session(t, workspace, session).Worktree, turns[0].Worktree)
	assert.NotEmpty(t, turns[0].Worktree)
}
