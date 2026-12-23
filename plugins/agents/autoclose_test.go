package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestCloseIfDoneKeepsASessionThatOwnsAScheduledJob(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{},
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	ws := f.workspace(t, newRepo(t))
	session := f.doneSession(t, ws)
	var job struct {
		ID string `json:"id"`
	}
	require.NoError(t, f.runAs(t, ws, session, "cron.add", map[string]any{"name": "Remind", "command": "agents.sessions", "in": "2h"}, &job))
	closed := func() bool {
		var reply struct {
			Closed bool `json:"closed"`
		}
		require.NoError(t, f.run(t, ws, "agents.close", map[string]any{"session": session, "ifDone": true}, &reply))
		return reply.Closed
	}

	assert.False(t, closed())
	assert.Equal(t, "done", f.session(t, ws, session).Status)

	require.NoError(t, f.run(t, ws, "cron.delete", map[string]any{"id": job.ID}, nil))
	assert.True(t, closed())
}
