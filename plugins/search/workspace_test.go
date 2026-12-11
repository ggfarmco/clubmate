package main_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const (
	agentsEcho  = `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"agents.search","title":"Search","hidden":true}]},"echoDelays":{"agents.search":100},"echoResults":{"agents.search":[{"session":"agt_1","title":"Plan review","status":"running","worktree":"/r/.worktrees/plan-ui"},{"session":"agt_2","title":"","status":"done","worktree":""}]}}`
	backlogEcho = `{"id":"backlog","name":"Backlog","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"backlog.list","title":"List","hidden":true}]},"echoResults":{"backlog.list":{"tasks":[%s]}}}`
	wikiEcho    = `{"id":"wiki","name":"Wiki","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"wiki.search","title":"Search","hidden":true}]},"echoResults":{"wiki.search":{"hits":[{"page":"notes/plan.md","title":"Plan","snippet":"x"}]}}}`
	docsEcho    = `{"id":"docs","name":"Docs","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"docs.list","title":"List","hidden":true}]},"echoResults":{"docs.list":{"docs":[{"path":"/r/docs/PLAN.md","rel":"docs/PLAN.md"},{"path":"/r/README.md","rel":"README.md"},{"path":"/plan/notes.md","rel":"/plan/notes.md"}]}}}`
)

type searchItem struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	Line   string `json:"line"`
	Target string `json:"target"`
}

type searchGroup struct {
	ID    string       `json:"id"`
	Title string       `json:"title"`
	Total int          `json:"total"`
	Items []searchItem `json:"items"`
}

type sourceError struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

type workspaceResult struct {
	Groups []searchGroup `json:"groups"`
	Errors []sourceError `json:"errors"`
}

func TestWorkspaceSearchMissingSourceIsSkipped(t *testing.T) {
	failing := strings.Replace(docsEcho, `"echoResults"`, `"echoErrors":{"docs.list":"boom"},"echoResults"`, 1)
	h, id := startWorkspace(t, tempDir(t), testutil.EchoPluginDirAs(t, tasksEcho(1), failing))

	got := searchWorkspace(t, h, id, map[string]any{"query": "task"})

	assert.Equal(t, []string{"tasks"}, groupIDs(got))
	errs := map[string]string{}
	for _, e := range got.Errors {
		errs[e.ID] = e.Error
	}
	assert.ElementsMatch(t, []string{"sessions", "wiki", "docs"}, mapKeys(errs))
	assert.Contains(t, errs["docs"], "boom")
}

func startWorkspace(t *testing.T, folder string, pluginDirs ...string) (*testutil.PluginHarness, string) {
	t.Helper()
	dirs := append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/search", "plugins/search/plugin.json")}, pluginDirs...)
	h := testutil.NewPluginHarness(t, dirs...)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{folder})
	require.NoError(t, err)
	ids := []string{"search"}
	for _, dir := range pluginDirs {
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		for _, e := range entries {
			ids = append(ids, e.Name())
		}
	}
	testutil.Eventually(t, func() bool {
		for _, id := range ids {
			if _, ok := h.Sup.Conn(id); !ok {
				return false
			}
		}
		return true
	}, 5*time.Second)
	return h, p.ID
}

func searchWorkspace(t *testing.T, h *testutil.PluginHarness, workspaceID string, args map[string]any) workspaceResult {
	t.Helper()
	var out workspaceResult
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "search.workspace", "workspaceId": workspaceID, "args": args}, &out))
	return out
}

func tasksEcho(n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"id":%d,"title":"Task %d","status":"todo"}`, i+1, i+1)
	}
	return fmt.Sprintf(backlogEcho, strings.Join(rows, ","))
}

func groupIDs(r workspaceResult) []string {
	ids := make([]string, 0, len(r.Groups))
	for _, g := range r.Groups {
		ids = append(ids, g.ID)
	}
	return ids
}

func mapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
