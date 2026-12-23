package main_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestQueuedPromptSurvivesRestart(t *testing.T) {
	t.Parallel()
	f := start(t, longTurn(t))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "long")
	agentID := f.agentID(t, workspace, session)
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })
	f.prompt(t, workspace, session, "follow up")
	testutil.Eventually(t, func() bool {
		raw, _, err := f.h.KV.Get(t.Context(), "agents", "session/"+workspace+"/"+session)
		require.NoError(t, err)
		return strings.Contains(string(raw), "follow up")
	}, wait)

	f.restartPlugin(t, workspace)

	f.waitStatus(t, workspace, session, "done")
	got := f.promptsTo(t, agentID, cutOffText)
	require.Len(t, got, 1)
	assert.True(t, strings.HasPrefix(got[0], "[Clubmate] "+cutOffText), got[0])
	assert.True(t, strings.HasSuffix(got[0], "\n\nfollow up"), got[0])
}
