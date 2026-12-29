package main_test

import (
	"clubmate/internal/testutil"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestAClosedJobKeepsItsRowAndItsNewNameReachesAClientAfterARestart(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_OLDER_AFTER=1ms"}, map[string]any{"resume": true})
	workspace := f.workspace(t, newRepo(t))
	f.waitStarted(t, workspace, f.newSession(t, workspace))
	job := func(plugin string, args map[string]any) string {
		var out child
		require.NoError(t, f.h.PluginCallResult(t, plugin, "command.run", map[string]any{"id": "agents.new", "workspaceId": workspace, "args": args}, &out))
		f.waitStarted(t, workspace, out.Session)
		require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": out.Session}, nil))
		return out.Session
	}
	news := job("cron", map[string]any{"cronJob": "cj_1", "jobName": "News", "title": "Look for news"})
	memory := job("memory", map[string]any{"title": "Memory tidy", "background": true})
	assert.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"jobName": "News"}, nil), "only the cron plugin")

	var page struct {
		Sessions []record `json:"sessions"`
		Cursor   string   `json:"cursor"`
		Removed  []string `json:"removed"`
	}
	f.waitSaved(t, workspace)
	// Take the cursor only once both jobs have crossed the older cutoff.
	testutil.Eventually(t, func() bool {
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"since": ""}, &page))
		for _, rec := range page.Sessions {
			if rec.ID == memory || rec.ID == news {
				return false
			}
		}
		return true
	}, wait)
	require.NoError(t, f.run(t, workspace, "agents.rename", map[string]any{"session": news, "title": "Read the news"}, nil))

	f.restartPlugin(t, workspace)

	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"since": page.Cursor}, &page))
	assert.Equal(t, []string{news}, page.Removed)
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"since": ""}, &page))
	screen, err := f.h.ScreenClient(t).Open(t.Context(), workspace, "agents.list", sdui.Params{"part": "list:runs"})
	require.NoError(t, err)
	require.Contains(t, string(screen.Tree()), "News")
}
