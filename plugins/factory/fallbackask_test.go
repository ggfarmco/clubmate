package main_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestAnAgentChangesFallbacksOnlyAfterTheUsersYes(t *testing.T) {
	e := newEnvWith(t, twoSessionsManifest)
	board := e.newBoard(e.ws, "development").ID
	type member struct {
		ID        string            `json:"id"`
		Fallbacks map[string]string `json:"fallbacks"`
	}
	var dev member
	require.NoError(t, e.call("", e.ws, "factory.agent-write", "", false, map[string]any{"name": "Dev", "roles": []string{"developer"}, "runtime": "claude"}, &dev))
	for _, role := range []string{"analyst", "architect", "qa", "security"} {
		require.NoError(t, e.call("", e.ws, "factory.fill", "", false, map[string]any{"board": board, "role": role, "filler": "user:local"}, nil))
	}
	require.NoError(t, e.call("", e.ws, "factory.board-on", "", false, map[string]any{"board": board}, nil))
	fallbacks := func() map[string]string {
		var team []member
		require.NoError(t, e.agent("agt_7", "factory.agents", nil, &team))
		require.Len(t, team, 1)
		return team[0].Fallbacks
	}
	want := []string{"question=user:local"}

	require.ErrorContains(t, e.agent("agt_7", "factory.agent-write", map[string]any{"agent": dev.ID, "name": "Dev", "roles": []string{"developer"}, "fallbacks": want}, nil), "factory_fallbacks_set")
	var asked struct {
		Status string `json:"status"`
	}
	require.NoError(t, e.agent("agt_7", "factory.fallbacks-set", map[string]any{"agents": []string{dev.ID}, "fallbacks": want}, &asked))
	require.Equal(t, "pending", asked.Status)
	require.Empty(t, fallbacks())

	e.restartFactory()
	testutil.Eventually(t, func() bool {
		open, err := e.h.KV.List(t.Context(), "factory", "boardask/")
		return err == nil && len(open) == 0
	}, 10*time.Second)
	require.Equal(t, map[string]string{"question": "user:local"}, fallbacks())
}
