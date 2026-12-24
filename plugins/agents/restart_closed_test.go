package main_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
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
	job("memory", map[string]any{"title": "Memory tidy", "background": true})
	assert.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"jobName": "News"}, nil), "only the cron plugin")

	var page struct {
		Cursor       string                  `json:"cursor"`
		Removed      []string                `json:"removed"`
		ClosedGroups []agentsapi.ClosedGroup `json:"closedGroups"`
	}
	f.waitSaved(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"since": ""}, &page))
	require.NoError(t, f.run(t, workspace, "agents.rename", map[string]any{"session": news, "title": "Read the news"}, nil))

	f.restartPlugin(t, workspace)

	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"since": page.Cursor}, &page))
	assert.Equal(t, []string{news}, page.Removed)
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"since": ""}, &page))
	require.Len(t, page.ClosedGroups, 1)
	var rows []string
	for _, row := range page.ClosedGroups[0].Rows {
		rows = append(rows, row.Key)
	}
	assert.Equal(t, []string{"job:memory:Memory tidy", "job:cron:News"}, rows)

	shows := func(n sdui.Node, id string) bool {
		raw, _ := json.Marshal(n)
		return strings.Contains(string(raw), `"id":"`+id+`"`)
	}
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return shows(n, "wt:closed:jobs") && !shows(n, news) })
	f.h.Event(t, workspace, "agents.sidebar", "sessions", "select", news)
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return shows(n, "wt:job:cron:News") && shows(n, news) })
}
