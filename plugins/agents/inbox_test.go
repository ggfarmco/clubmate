package main

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

var inboxT0 = time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)

func inboxAt(s int) time.Time { return inboxT0.Add(time.Duration(s) * time.Second) }

func inboxInfo(rec record, since int) sessionInfo {
	rec.CreatedAt, rec.UpdatedAt = inboxT0, inboxAt(100)
	info := sessionInfo{record: &rec, NeedsYou: needsYou(rec)}
	if info.NeedsYou {
		at := inboxAt(since)
		info.NeedsYouSince = &at
	}
	return info
}

func TestSidebarNeedsYouIgnoresFold(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "agt_w", Worktree: orderHome, Status: statusWaiting},
	}
	infos := make([]sessionInfo, 0, len(recs))
	rows := make([]sessionRow, 0, len(recs))
	for i, rec := range recs {
		infos = append(infos, inboxInfo(rec, 10+i))
		rows = append(rows, sessionRow{Rec: infos[i].record})
	}
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	folded := map[string]bool{inboxNeedsKey: true}
	tree := nodesOf(sidebarView(rows, "", folded, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]
	items := tree.Props["items"].([]sdui.TreeItem)
	needs := items[0]
	require.Equal(t, groupPrefix+inboxNeedsKey, needs.ID)
	assert.True(t, needs.Expanded)
	assert.True(t, needs.Fixed)
	require.Len(t, needs.Children, 1)
	assert.Equal(t, "agt_w", needs.Children[0].MirrorOf)
	require.Len(t, items, 2)
	assert.Equal(t, groupPrefix+orderHome, items[1].ID)
	assert.True(t, items[1].Fixed)
}

func TestNeedsYouGroupCountsEveryEntryWhenTheListIsCut(t *testing.T) {
	t.Parallel()
	infos := make([]sessionInfo, 0, inboxCap+2)
	rows := make([]sessionRow, 0, inboxCap+2)
	for i := range inboxCap + 2 {
		infos = append(infos, inboxInfo(record{ID: "agt_w" + strconv.Itoa(i), Worktree: orderHome, Status: statusWaiting}, 10+i))
		rows = append(rows, sessionRow{Rec: infos[i].record})
	}
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)

	tree := nodesOf(sidebarView(rows, "", nil, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]

	needs := tree.Props["items"].([]sdui.TreeItem)[0]
	assert.Len(t, needs.Children, inboxCap+1)
	assert.Equal(t, strconv.Itoa(inboxCap+2), needs.Detail)
}

func TestCollapseOfNeedsYouIsNotStored(t *testing.T) {
	t.Parallel()
	p := &workspaceUI{collapsed: map[string]bool{}, folds: true}
	a := &app{host: scriptedHost(t, func(string, string) any { return nil }), ui: map[string]*workspaceUI{"ws": p}}
	for _, id := range []string{inboxNeedsKey, closedKey} {
		require.NoError(t, a.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws", Slot: sidebarSlot, Action: actCollapse, Value: json.RawMessage(strconv.Quote(groupPrefix + id))}))
	}
	assert.Equal(t, map[string]bool{closedKey: true}, p.collapsed)
}

func TestInboxExpandSurvivesRestart(t *testing.T) {
	t.Parallel()
	h := kvHost(t)
	first := &app{host: h, ui: map[string]*workspaceUI{}}
	require.NoError(t, first.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws", Slot: sidebarSlot, Action: actSelect, Value: json.RawMessage(strconv.Quote(inboxMoreKey + "open"))}))

	restarted := &app{host: h, ui: map[string]*workspaceUI{}}
	more, err := restarted.inboxMore(t.Context(), "ws")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"open": true}, more)
}

func kvHost(t *testing.T) *pluginsdk.Host {
	t.Helper()
	var mu sync.Mutex
	stored := map[string]json.RawMessage{}
	coreSide, pluginSide := net.Pipe()
	core := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		var p struct {
			Key   string
			Value json.RawMessage
		}
		if req.Params != nil {
			_ = json.Unmarshal(*req.Params, &p)
		}
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case "storage.set":
			stored[p.Key] = p.Value
		case "storage.get":
			if v, ok := stored[p.Key]; ok {
				return map[string]any{"found": true, "value": v}, nil
			}
		}
		return nil, nil
	}))
	t.Cleanup(func() { core.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{
			Init: func(_ context.Context, h *pluginsdk.Host) error {
				ready <- h
				return nil
			},
		})
	}()
	require.NoError(t, core.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "test"}, nil))
	return <-ready
}

func TestFoldedParentHidesItsRowsThatNeedYouAndCountsThem(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	rows := []sessionRow{
		{Rec: &record{ID: "r", Worktree: "/w", Status: statusDone, CreatedAt: at}},
		{Rec: &record{ID: "o", Worktree: "/w", Status: statusDone, ParentSession: "r", CreatedAt: at.Add(time.Minute)}},
	}
	for i := range 5 {
		rec := &record{ID: "k" + strconv.Itoa(i), Worktree: "/w", Status: statusDone, ParentSession: "o", CreatedAt: at.Add(time.Duration(2+i) * time.Minute)}
		if i == 2 || i == 4 {
			rec.Status, rec.UpdatedAt = statusWaiting, at.Add(time.Hour)
		}
		rows = append(rows, sessionRow{Rec: rec})
	}

	root := findItem(treeItems(t, rows, nil), "r")
	require.NotNil(t, root)
	assert.False(t, root.Fixed || root.Expanded)
	assert.Empty(t, root.Children)
	assert.Equal(t, "2 need you", root.Detail)
	assert.Equal(t, statusTones[statusWaiting], root.DetailTone)

	orch := findItem(treeItems(t, rows, map[string]bool{expandPrefix + "r": false}), "o")
	require.NotNil(t, orch)
	assert.Empty(t, orch.Children)
	assert.Equal(t, "2 need you", orch.Detail)

	rows[1].Rec.Status, rows[1].Rec.UpdatedAt = statusWaiting, at.Add(time.Hour)
	asking := findItem(treeItems(t, rows, map[string]bool{expandPrefix + "r": false}), "o")
	require.NotNil(t, asking)
	assert.Equal(t, "↑ asks · 2 below", asking.Detail)
}

func TestFoldedParentLiftedIntoNeedsYouKeepsItsFoldedCount(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "o", Worktree: orderHome, Title: "Build", Status: statusDone},
		{ID: "k1", Worktree: orderHome, Title: "T8", Status: statusWaiting, ParentSession: "o"},
		{ID: "k2", Worktree: orderHome, Title: "Fix", Status: statusWaiting, ParentSession: "o"},
	}
	infos := make([]sessionInfo, 0, len(recs))
	rows := make([]sessionRow, 0, len(recs))
	for i, rec := range recs {
		infos = append(infos, inboxInfo(rec, 10*i))
		rows = append(rows, sessionRow{Rec: infos[i].record})
	}
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	require.Equal(t, groupNeedsYou, infos[0].Group)
	tree := nodesOf(sidebarView(rows, "", nil, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]
	items := tree.Props["items"].([]sdui.TreeItem)
	home := findItem(items, groupPrefix+orderHome)
	require.NotNil(t, home)
	parent := findItem(home.Children, "o")
	require.NotNil(t, parent)
	assert.Equal(t, "2 need you", parent.Detail)
	assert.Equal(t, statusTones[statusWaiting], parent.DetailTone)
}

func TestFoldedParentThatAsksAlsoCountsTheAskersBelow(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "o", Worktree: orderHome, Title: "Build", Status: statusWaiting},
		{ID: "k", Worktree: orderHome, Title: "Fix", Status: statusWaiting, ParentSession: "o"},
		{ID: "p", Worktree: orderHome, Title: "Plan", Status: statusWaiting},
		{ID: "d", Worktree: orderHome, Title: "Draft", Status: statusDone, ParentSession: "p"},
	}
	infos := make([]sessionInfo, 0, len(recs))
	rows := make([]sessionRow, 0, len(recs))
	for i, rec := range recs {
		infos = append(infos, inboxInfo(rec, 10*i))
		rows = append(rows, sessionRow{Rec: infos[i].record})
	}
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	setListRows(infos, nil)
	item := func(id string, collapsed map[string]bool) *sdui.TreeItem {
		tree := nodesOf(sidebarView(rows, "", collapsed, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]
		home := findItem(tree.Props["items"].([]sdui.TreeItem), groupPrefix+orderHome)
		require.NotNil(t, home)
		found := findItem(home.Children, id)
		require.NotNil(t, found)
		return found
	}

	folded := item("o", nil)
	assert.Equal(t, "↑ asks · 1 below", folded.Detail)
	assert.Equal(t, statusTones[statusWaiting], folded.DetailTone)
	assert.Empty(t, folded.Tone)
	assert.Equal(t, asksWord, item("o", map[string]bool{expandPrefix + "o": false}).Detail)
	assert.Equal(t, asksWord, item("p", nil).Detail)

	require.NotNil(t, infos[0].RowFolded)
	assert.Equal(t, folded.Detail, *infos[0].RowFolded)
	assert.Equal(t, asksWord, infos[0].RowLine)
	assert.Nil(t, infos[1].RowFolded)
	require.NotNil(t, infos[2].RowFolded)
	assert.Empty(t, *infos[2].RowFolded)
}

func TestLiftedNeedNamesAndOpensTheOldestAskerBelow(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "r", Worktree: orderHome, Title: "Board", Status: statusDone},
		{ID: "o", Worktree: orderHome, Title: "Build", Status: statusDone, ParentSession: "r"},
		{ID: "k1", Worktree: orderHome, Title: "T8", Status: statusWaiting, ParentSession: "o"},
		{ID: "k2", Worktree: orderHome, Title: "Fix", Status: statusWaiting, ParentSession: "o"},
	}
	infos := []sessionInfo{inboxInfo(recs[0], 0), inboxInfo(recs[1], 0), inboxInfo(recs[2], 30), inboxInfo(recs[3], 20)}
	infos[2].PendingSummary = &pendingSummary{Kind: "land", Text: "Land anyway?"}
	infos[3].PendingSummary = &pendingSummary{Kind: "land", Text: "Review asks for changes"}
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	assert.Equal(t, "k2", infos[0].InboxTarget)
	assert.Equal(t, "2 below · Fix: Review asks for changes", infos[0].InboxWords)

	rows := []sessionRow{{Rec: infos[0].record}, {Rec: infos[1].record}, {Rec: infos[2].record}, {Rec: infos[3].record}}
	tree := nodesOf(sidebarView(rows, "", nil, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]
	needs := tree.Props["items"].([]sdui.TreeItem)[0]
	require.Len(t, needs.Children, 1)
	assert.Equal(t, mirrorPrefix+"r", needs.Children[0].ID)
	assert.Equal(t, "k2", needs.Children[0].MirrorOf)
	assert.Equal(t, "2 below · Fix: Review asks for changes", needs.Children[0].Caption)
}

func TestAskerUnderACardEntryIsNotCountedBelowItsParent(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "p", Worktree: orderHome, Title: "Board", Status: statusDone},
		{ID: "c", Worktree: orderHome, Title: "Build", Status: statusWaiting, ParentSession: "p"},
	}
	infos := []sessionInfo{inboxInfo(recs[0], 0), inboxInfo(recs[1], 20)}
	infos = append(infos, cardInfo("ws", homeNeed{Home: "factory", Entry: needEntry{ID: "fc_1", Title: "Pick", Text: "Which?", Session: "c"}}))
	underCards(infos)
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	assert.Empty(t, infos[0].InboxTarget)
	assert.Empty(t, infos[0].InboxWords)
	assert.Empty(t, infos[2].InboxTarget)
}

func TestParentOfAskerUnderACardEntryIsNotANeedsYouEntry(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "p", Worktree: orderHome, Title: "Board", Status: statusRunning},
		{ID: "c", Worktree: orderHome, Title: "Build", Status: statusWaiting, ParentSession: "p"},
	}
	infos := []sessionInfo{inboxInfo(recs[0], 0), inboxInfo(recs[1], 20)}
	infos = append(infos, cardInfo("ws", homeNeed{Home: "factory", Entry: needEntry{ID: "fc_1", Title: "Pick", Text: "Which?", Session: "c"}}))
	underCards(infos)
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	assert.Equal(t, groupRunning, infos[0].Group)
	var ids []string
	for _, entry := range inboxOf(infos) {
		ids = append(ids, entry.ID)
	}
	assert.Equal(t, []string{"fc_1"}, ids)
	var count int
	for _, info := range infos {
		if strings.HasPrefix(info.InboxKey, inboxNeeds) {
			count++
		}
	}
	assert.Equal(t, 1, count)
	assert.Equal(t, 1, activityOf(infos).NeedsYou)
}
