package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const orderHome = "/r/m"

func orderRecs(t0 time.Time) []record {
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	return []record{
		{ID: "agt_b1", Worktree: "/r/b", Status: statusDone, CreatedAt: at(1), UpdatedAt: at(1)},
		{ID: "agt_a1", Worktree: "/r/a", Status: statusDone, CreatedAt: at(2), UpdatedAt: at(2)},
		{ID: "agt_m1", Worktree: orderHome, Status: statusDone, CreatedAt: at(3), UpdatedAt: at(3)},
		{ID: "agt_b2", Worktree: "/r/b", Status: statusDone, CreatedAt: at(4), UpdatedAt: at(4)},
		{ID: "agt_c1", Worktree: "/r/b", lineage: lineage{ParentSession: "agt_b2"}, Status: statusDone, CreatedAt: at(5), UpdatedAt: at(5)},
		{ID: "agt_c2", Worktree: "/r/b", lineage: lineage{ParentSession: "agt_b2"}, Status: statusRunning, CreatedAt: at(6), UpdatedAt: at(6)},
	}
}

func sidebarOrder(recs []record) []string {
	recs = slices.Clone(recs)
	slices.SortFunc(recs, startedFirst)
	rows := make([]sessionRow, 0, len(recs))
	for _, rec := range recs {
		rows = append(rows, sessionRow{Rec: rec})
	}
	tree := sidebarView(rows, "", map[string]bool{expandPrefix + "agt_b2": false, closedKey: false}, time.Now(), orderHome, groupKeys(recs, orderHome), sidebarSearch{}, 0, sidebarPlus{}, nil)
	var walk func(items []sdui.TreeItem) []string
	walk = func(items []sdui.TreeItem) []string {
		var out []string
		for _, item := range items {
			out = append(out, item.ID)
			out = append(out, walk(item.Children)...)
		}
		return out
	}
	return walk(nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem))
}

func TestSidebarOrderIgnoresActivityAndState(t *testing.T) {
	t.Parallel()
	recs := orderRecs(time.Now())
	before := sidebarOrder(recs)
	assert.Equal(t, []string{"wt:" + orderHome, "agt_m1", "wt:/r/b", "agt_b1", "agt_b2", "agt_c1", "agt_c2", "wt:/r/a", "agt_a1"}, before)

	recs[0].UpdatedAt = recs[0].UpdatedAt.Add(time.Hour)
	recs[1].Status = statusRunning
	recs[3].Status = statusRunning
	assert.Equal(t, before, sidebarOrder(recs))
}

func TestSidebarNewSessionAppendsToItsGroup(t *testing.T) {
	t.Parallel()
	t0 := time.Now()
	recs := orderRecs(t0)
	recs[0].Status = statusClosed
	recs = append(recs,
		record{ID: "agt_a0", Worktree: "/r/a", Status: statusRunning, CreatedAt: t0.Add(7 * time.Second)},
		record{ID: "agt_c3", Worktree: "/r/b", lineage: lineage{ParentSession: "agt_b2"}, Status: statusRunning, CreatedAt: t0.Add(8 * time.Second)},
	)
	assert.Equal(t, []string{"wt:" + orderHome, "agt_m1", "wt:/r/b", "agt_b2", "agt_c1", "agt_c2", "agt_c3", "wt:/r/a", "agt_a1", "agt_a0", "wt:" + closedKey, "agt_b1"}, sidebarOrder(recs))
}

func TestListKeysStayPutAndSortLikeStart(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	infosOf := func(recs []record) []sessionInfo {
		slices.SortFunc(recs, startedFirst)
		out := make([]sessionInfo, 0, len(recs))
		for _, rec := range recs {
			out = append(out, sessionInfo{record: rec})
		}
		setOrder(out, orderHome)
		return out
	}
	keysOf := func(infos []sessionInfo) map[string][2]string {
		out := map[string][2]string{}
		for _, info := range infos {
			out[info.ID] = [2]string{info.ListKey, info.ListGroupKey}
		}
		return out
	}
	recs := []record{
		{ID: "agt_2", Worktree: "/r/b", CreatedAt: t0},
		{ID: "agt_1", Worktree: "/r/b", CreatedAt: t0},
		{ID: "agt_3", Worktree: "/r/a", CreatedAt: t0.Add(500 * time.Millisecond)},
		{ID: "agt_4", Worktree: orderHome, CreatedAt: t0.Add(time.Second)},
	}
	before := infosOf(slices.Clone(recs))
	byKey := slices.Clone(before)
	slices.SortFunc(byKey, func(x, y sessionInfo) int { return strings.Compare(x.ListKey, y.ListKey) })
	assert.Equal(t, []string{"agt_1", "agt_2", "agt_3", "agt_4"}, idsOf(byKey))
	slices.SortStableFunc(byKey, func(x, y sessionInfo) int { return strings.Compare(x.ListGroupKey, y.ListGroupKey) })
	assert.Equal(t, []string{"agt_4", "agt_1", "agt_2", "agt_3"}, idsOf(byKey))

	recs[0].UpdatedAt, recs[1].Status = t0.Add(time.Hour), statusRunning
	recs = append(recs, record{ID: "agt_5", Worktree: "/r/b", CreatedAt: t0.Add(2 * time.Second)}, record{ID: "agt_6", Worktree: "/r/c", CreatedAt: t0.Add(3 * time.Second)})
	after := keysOf(infosOf(recs))
	delete(after, "agt_5")
	delete(after, "agt_6")
	assert.True(t, maps.Equal(keysOf(before), after))
}

func TestSidebarKeepsTheNewestAndPicksTheNewest(t *testing.T) {
	t.Parallel()
	t0 := time.Now()
	recs := make([]record, 0, maxSidebarRows+2)
	for i := range maxSidebarRows + 2 {
		recs = append(recs, record{ID: fmt.Sprintf("agt_%04d", i), CreatedAt: t0.Add(time.Duration(i) * time.Second)})
	}
	recs[len(recs)-1].Night = "sleep"
	window := sidebarWindow(recs, nil)
	assert.Equal(t, []string{"agt_0002", "agt_1001"}, []string{window[0].ID, window[len(window)-1].ID})
	assert.Equal(t, "agt_1000", newestPick(window))

	older := sidebarWindow(recs, map[string]bool{"agt_0000": true})
	assert.Equal(t, []string{"agt_0000", "agt_0002"}, idsOfRecs(older[:2]))
	assert.Len(t, older, maxSidebarRows+1)
}

func idsOf(infos []sessionInfo) []string {
	out := make([]string, 0, len(infos))
	for _, info := range infos {
		out = append(out, info.ID)
	}
	return out
}

func TestListRowsSendTheMacRowWords(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	recs := []record{
		{ID: "agt_w", Worktree: orderHome, Status: statusWaiting, CreatedAt: at(1), UpdatedAt: at(1)},
		{ID: "agt_e", Worktree: orderHome, Status: statusError, Error: "claude: exit status 2", CreatedAt: at(2), UpdatedAt: at(2)},
		{ID: "agt_d", Worktree: orderHome, Status: statusRunning, OpenOnSelect: []gatedDoc{{Path: "/r/m/docs/agents.md"}, {Path: "/r/m/a.md", Title: "Plan"}, {Path: "/r/m/a.md#step-2", For: "agt_child", Title: "Plan"}}, CreatedAt: at(3), UpdatedAt: at(3)},
		{ID: "agt_o", Worktree: orderHome, Status: statusDone, OpenCount: 2, CreatedAt: at(4), UpdatedAt: at(4)},
		{ID: "agt_ok", Worktree: orderHome, lineage: lineage{ParentSession: "agt_o"}, Status: statusDone, OpenCount: 1, CreatedAt: at(5), UpdatedAt: at(5)},
		{ID: "agt_x", Worktree: orderHome, Status: statusClosed, OpenCount: 1, CreatedAt: at(6), UpdatedAt: at(6)},
		{ID: "agt_n", Worktree: orderHome, Status: statusDone, Run: &agentsapi.Run{ID: "run_1"}, CreatedAt: at(7), UpdatedAt: at(7)},
		{ID: "agt_q", Worktree: orderHome, Status: statusIdle, CreatedAt: at(8), UpdatedAt: at(8)},
		{ID: "agt_qr", Worktree: orderHome, Status: statusRunning, CreatedAt: at(9), UpdatedAt: at(9)},
		{ID: "agt_qh", Worktree: orderHome, Status: statusDone, CreatedAt: at(10), UpdatedAt: at(10)},
		{ID: "agt_why", Worktree: orderHome, Status: statusDone, AskDocs: []string{"ask-1"}, AskDocLine: askWriteWhy, CreatedAt: at(11), UpdatedAt: at(11)},
	}
	owned := &queueOwned{Queue: "q1", Into: "main", Branches: 2, Word: wordLanding, Tone: toneAccent, Line: "landing · 2 branches → main", Waits: true}
	head := &queueOwned{Queue: "q1", Into: "main", Branches: 1, Word: wordLanding, Tone: toneAccent, Line: "landing · 1 branch → main"}
	infos := make([]sessionInfo, 0, len(recs)+2)
	rows := make([]sessionRow, 0, len(recs))
	for _, rec := range recs {
		info := sessionInfo{record: rec, NeedsYou: needsYou(rec)}
		row := sessionRow{Rec: rec}
		if rec.ID == "agt_q" || rec.ID == "agt_qr" {
			info.QueueOwner, row.Owner = owned, owned
		}
		if rec.ID == "agt_qh" {
			info.QueueOwner, row.Owner = head, head
		}
		infos = append(infos, info)
		rows = append(rows, row)
	}
	infos = append(infos, runInfo("w", runNeed{Run: "run_1", Kind: needStep, Request: "step-1", Since: at(7)}), trustInfo("w", trustNeed{Gate: "gt_1", Waits: 1, Since: at(8)}))
	setGroups(infos)
	var memo inboxMemo
	memo.apply("w", infos)
	setListRows(infos, nil)

	words := map[string][4]string{}
	for _, info := range infos {
		words[info.ID] = [4]string{info.RowWord, info.RowLine, info.RowTone, info.RowGlyph}
	}
	assert.Equal(t, map[string][4]string{
		"agt_w":   {asksWord, asksWord, ""},
		"agt_e":   {"failed · exit 2", "failed · exit 2", toneDanger},
		"agt_d":   {docWord, "▤ wants to show agents.md", ""},
		"agt_o":   {},
		"agt_ok":  {},
		"agt_x":   {},
		"agt_n":   {},
		"agt_q":   {wordLanding, "landing · 2 branches → main", toneAccent, queueGlyph},
		"agt_qr":  {wordLanding, "landing · 2 branches → main", toneAccent},
		"agt_qh":  {wordLanding, "landing · 1 branch → main", toneAccent},
		"agt_why": {askWriteWhy, askWriteWhy},
		"run_1":   {asksWord, asksWord, ""},
		"gt_1":    {},
	}, words)
	assert.Equal(t, []docWaiting{{Path: "/r/m/docs/agents.md", Title: "agents.md", Kind: "markdown", Rel: "docs/agents.md"}, {Path: "/r/m/a.md", Title: "Plan", Kind: "markdown", Rel: "a.md"}}, infos[2].DocsWaiting)
	assert.Equal(t, []int{0, 0, 0, 3, 0, 0}, []int{infos[0].ListOpen, infos[1].ListOpen, infos[2].ListOpen, infos[3].ListOpen, infos[4].ListOpen, infos[5].ListOpen})

	tree := sidebarView(rows, "", map[string]bool{}, t0, orderHome, groupKeys(recs, orderHome), sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos))
	items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	for _, id := range []string{"agt_w", "agt_e", "agt_d", "agt_o", "agt_q", runPrefix + "run_1"} {
		item := findItem(items, id)
		if assert.NotNil(t, item, id) {
			want := words[strings.TrimPrefix(id, runPrefix)]
			assert.Equal(t, [2]string{want[0], want[2]}, [2]string{item.Detail, item.DetailTone}, id)
		}
	}
	assert.Equal(t, queueGlyph, findItem(items, "agt_q").Icon)
	assert.Equal(t, statusIcons[statusRunning], findItem(items, "agt_qr").Icon)
	assert.Equal(t, groupPrefix+inboxNeedsKey, items[0].ID)
	assert.Equal(t, "4", items[0].Detail)
}

func TestGroupLabelsNameTheBranchAndRunsSitWithTheirFirstNode(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	infos := []sessionInfo{
		{record: record{ID: "agt_m", Worktree: orderHome, CreatedAt: t0}},
		{record: record{ID: "agt_g2", Worktree: "/r/wt/feat-x", Run: &agentsapi.Run{ID: "run_1"}, CreatedAt: t0.Add(2 * time.Second)}},
		{record: record{ID: "agt_g1", Worktree: "/r/wt/feat-x", Run: &agentsapi.Run{ID: "run_1"}, CreatedAt: t0.Add(time.Second)}},
		runInfo("w", runNeed{Run: "run_1", Since: t0.Add(time.Hour)}),
	}
	setOrder(infos, orderHome)
	setGroupLabels(infos, func(worktree string) string {
		if worktree == orderHome {
			return "main"
		}
		return ""
	})
	assert.Equal(t, []string{"main", "feat-x", "feat-x", "feat-x"}, []string{infos[0].ListGroupLabel, infos[1].ListGroupLabel, infos[2].ListGroupLabel, infos[3].ListGroupLabel})
	assert.Equal(t, infos[2].ListKey, infos[3].ListKey)
	assert.Equal(t, infos[2].ListGroupKey, infos[3].ListGroupKey)
}

func TestSessionsSinceFailsWhenTheWorkspaceCannotBeRead(t *testing.T) {
	h := scriptedHost(t, func(method, _ string) any {
		if method == "workspace.get" {
			return "unreadable"
		}
		return nil
	})
	a := &app{host: h}
	since := ""

	_, err := a.sessionsCommand(t.Context(), pluginsdk.CommandRun{WorkspaceID: "prj_1"}, sessionsArgs{Since: &since})
	assert.Error(t, err)
}

func idsOfRecs(recs []record) []string {
	out := make([]string, 0, len(recs))
	for _, rec := range recs {
		out = append(out, rec.ID)
	}
	return out
}
