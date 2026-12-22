package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

func taskRows(now time.Time) []sessionRow {
	task := &taskRecord{Slug: "pause", Repos: []taskRepo{
		{Path: "/r/snapshot", Name: "shop-reports", Order: 1, State: landMerged, Session: "agt_a"},
		{Path: "/r/auth", Name: "shop-accounts", Order: 2, State: landFailed, Session: "agt_b"},
		{Path: "/r/shop", Name: "shop-inventory", Order: 3, State: landRunning, Session: "agt_c"},
		{Path: "/r/web", Name: "web", Order: 4, State: landAsking, Session: "agt_d"},
		{Path: "/r/bff", Name: "mobile-bff", Order: 5, State: landWaits},
		{Path: "/r/etl", Name: "analytics-etl", Order: 6, State: landWaits},
	}}
	owner := record{ID: "agt_o", Worktree: "/r/a", Title: "Listing pause reason", Status: statusDone, Task: task, ConnectRequests: []connectRequest{
		{ID: "cr_1", Repos: []connectRepo{{Path: "/r/etl", Name: "analytics-etl", State: repoPending}, {Path: "/r/new", Name: "new-repo", State: repoPending}}},
	}}
	kid := func(id, repo, status string) *record {
		return &record{ID: id, Worktree: repo, Title: "Long task title of " + id, Status: status, ParentSession: "agt_o", RepoPath: repo}
	}
	return []sessionRow{
		{Rec: &owner},
		{Rec: kid("agt_d", "/r/web", statusWaiting)},
		{Rec: kid("agt_c", "/r/shop", statusRunning), Started: now.Add(-4 * time.Minute)},
		{Rec: kid("agt_b", "/r/auth", statusError)},
		{Rec: kid("agt_a", "/r/snapshot", statusDone)},
		{Rec: &record{ID: "agt_x", Worktree: "/r/a", Title: "Helper", Status: statusDone, ParentSession: "agt_o"}},
	}
}

func TestStepSkipsRowsWithNoSession(t *testing.T) {
	t.Parallel()
	now := time.Now()
	collapsed := map[string]bool{expandPrefix + "agt_o": true}
	raw, err := json.Marshal(sidebarView(taskRows(now), "agt_d", collapsed, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil))
	require.NoError(t, err)
	assert.Equal(t, "agt_o", stepSession(raw, 1, ""))
	assert.Equal(t, "agt_b", stepSession(raw, -1, ""))
}

func TestCrumbCarriesThePositionAndTheKeys(t *testing.T) {
	t.Parallel()
	node := crumbNode("agt_c", repoCrumb{Parent: "Listing", Repo: "shop", At: 3, Of: 8, Prev: "agt_b"})
	require.NoError(t, internalsdui.Validate(sdui.VStack(node)))
	assert.Equal(t, "3 of 8", node.Props["note"])
	assert.Equal(t, prevKey, node.Children[0].Props["shortcut"])
	assert.NotEqual(t, true, node.Children[0].Props["disabled"])
	assert.Equal(t, true, node.Children[1].Props["disabled"])

	sc := screen{Crumb: &repoCrumb{Waits: "waits for shop-accounts"}}
	assert.Equal(t, []sdui.HeaderBadge{{Text: "waits for shop-accounts"}}, nodesOf(header(sc), "header")[0].Props["badges"])
}

func textsOf(n sdui.Node) []string {
	var out []string
	for _, text := range nodesOf(n, "text") {
		if s, ok := text.Props["text"].(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestFolderSheetView(t *testing.T) {
	t.Parallel()
	sheet := &folderSheet{ticked: map[string]bool{}, impact: folderImpactResult{
		Name: "shop-accounts", Workspace: "shop", Path: "/r/auth",
		Worktrees: []folderWorktree{{Path: "/r/auth/.worktrees/x", Branch: "feat/x`y", Read: true, Dirty: 1, Unpushed: 2}, {Path: "/r/auth/.worktrees/z", Branch: "z", Read: true, Unread: true}, {Path: "/r/auth/.worktrees/w", Branch: "w"}},
		Graphs:    []string{"scope-lint"}, Hooks: []string{"setup.sh", "teardown.sh"}, Instructions: []string{"CLAUDE.md"}, Skills: []string{"a", "b"},
		TrustedGraphs: []string{"scope-lint"}, TrustedHooks: true, CronJobs: []folderJob{{ID: "cj_1", Name: "night*ly"}},
	}}
	holds := folderHolds{sessions: []folderSession{{Title: "t", Status: statusClosed}}}

	view := sheet.view(holds)
	require.NoError(t, internalsdui.Validate(sdui.VStack(view)))
	assert.Equal(t, "Remove shop-accounts from shop?", view.Props["title"])
	assert.Equal(t, folderRefused, view.Props["note"])
	rows, _ := nodesOf(view, "impact")[0].Props["rows"].([]sdui.ImpactRow)
	titles := make([]string, 0, len(rows))
	for _, r := range rows {
		titles = append(titles, r.Title)
	}
	assert.Equal(t, []string{"Sessions", "Worktrees", "Graphs", "Worktree hooks", "Agent instructions", "Kept", "Cron jobs", "Untouched"}, titles)
	assert.Len(t, nodesOf(view, "toggle"), 1)
	buttons := nodesOf(view, "button")
	assert.Equal(t, "Remove from shop", buttons[1].Props["label"])
	assert.Equal(t, sdui.VariantPrimary, buttons[1].Props["variant"])
	assert.Equal(t, "cmd+return", buttons[1].Props["shortcut"])

	sheet.ticked["/r/auth/.worktrees/x"] = true
	buttons = nodesOf(sheet.view(holds), "button")
	assert.Equal(t, "Remove · lose 1 file", buttons[1].Props["label"])
	assert.Equal(t, sdui.VariantDanger, buttons[1].Props["variant"])

	held := holds
	held.blockers = []folderSession{{Title: "Fix auth", Status: statusRunning}}
	refused := sheet.view(held)
	assert.Equal(t, "Refused: 1 session works there.", refused.Props["note"])
	assert.Equal(t, true, nodesOf(refused, "button")[1].Props["disabled"])
	assert.Contains(t, textsOf(refused), "Fix auth is running")
}
