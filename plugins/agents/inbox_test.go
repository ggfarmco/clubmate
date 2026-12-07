package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

var inboxT0 = time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)

func inboxAt(s int) time.Time { return inboxT0.Add(time.Duration(s) * time.Second) }

func inboxInfo(rec record, since int) sessionInfo {
	rec.CreatedAt, rec.UpdatedAt = inboxT0, inboxAt(100)
	info := sessionInfo{record: rec, NeedsYou: needsYou(rec)}
	if info.NeedsYou {
		at := inboxAt(since)
		info.NeedsYouSince = &at
	}
	return info
}

func inboxInfos(aSince int) []sessionInfo {
	infos := []sessionInfo{
		inboxInfo(record{ID: "agt_a", Worktree: orderHome, Status: statusWaiting}, aSince),
		inboxInfo(record{ID: "agt_b", Worktree: "/r/b", Status: statusWaiting}, 10),
		inboxInfo(record{ID: "agt_p", Worktree: orderHome, Status: statusRunning}, 0),
		inboxInfo(record{ID: "agt_k", Worktree: orderHome, lineage: lineage{ParentSession: "agt_p"}, Status: statusWaiting}, 5),
		inboxInfo(record{ID: "agt_o", Worktree: orderHome, Status: statusDone, OpenCount: 2, OpenSince: inboxAt(1)}, 0),
		inboxInfo(record{ID: "agt_r", Worktree: orderHome, Status: statusRunning}, 0),
		inboxInfo(record{ID: "agt_x", Worktree: orderHome, Status: statusClosed}, 0),
		runInfo("ws", runNeed{Run: "run_1", Title: "Nightly", Since: inboxAt(20)}),
	}
	setGroups(infos)
	return infos
}

func inboxKeys(infos []sessionInfo) map[string]string {
	keys := map[string]string{}
	for _, info := range infos {
		if info.InboxKey != "" {
			keys[info.ID] = info.InboxKey
		}
	}
	return keys
}

func TestInboxKeysPutNeedsYouBeforeOpenLongestWaitingFirst(t *testing.T) {
	t.Parallel()
	var memo inboxMemo
	infos := inboxInfos(30)
	memo.apply("ws", infos)
	var order []string
	for _, entry := range inboxOf(infos) {
		order = append(order, entry.ID)
	}
	assert.Equal(t, []string{"agt_p", "agt_b", "run_1", "agt_a", "agt_o"}, order)
	keys := inboxKeys(infos)
	assert.Len(t, keys, 5)
	assert.Equal(t, "0"+inboxAt(5).Format(startLayout)+" agt_p", keys["agt_p"])
	assert.Equal(t, "1"+inboxAt(1).Format(startLayout)+" agt_o", keys["agt_o"])
}

func TestInboxKeyHoldsWhileWaitingAndRenewsAfterLeaving(t *testing.T) {
	t.Parallel()
	var memo inboxMemo
	first := inboxInfos(30)
	memo.apply("ws", first)
	key := inboxKeys(first)["agt_a"]

	moved := inboxInfos(40)
	memo.apply("ws", moved)
	assert.Equal(t, key, inboxKeys(moved)["agt_a"])

	left := inboxInfos(40)
	left[0].Status, left[0].NeedsYou, left[0].NeedsYouSince = statusRunning, false, nil
	for i := range left {
		left[i].Group = ""
	}
	setGroups(left)
	memo.apply("ws", left)
	assert.NotContains(t, inboxKeys(left), "agt_a")

	back := inboxInfos(50)
	memo.apply("ws", back)
	assert.Equal(t, "0"+inboxAt(50).Format(startLayout)+" agt_a", inboxKeys(back)["agt_a"])
}

func TestInboxKeyRenewsForANeedThatLeftAndCameBack(t *testing.T) {
	t.Parallel()
	var memo inboxMemo
	memo.apply("ws", inboxInfos(30))
	other := []sessionInfo{inboxInfo(record{ID: "agt_w", Workspace: "other", Worktree: orderHome, Status: statusWaiting}, 5)}
	setGroups(other)
	memo.apply("other", other)

	gone := inboxInfos(30)
	memo.apply("ws", gone[:len(gone)-1])

	back := inboxInfos(30)
	back[len(back)-1] = runInfo("ws", runNeed{Run: "run_1", Title: "Nightly", Since: inboxAt(60)})
	setGroups(back)
	memo.apply("ws", back)
	assert.Equal(t, "0"+inboxAt(60).Format(startLayout)+" run_1", inboxKeys(back)["run_1"])

	again := []sessionInfo{inboxInfo(record{ID: "agt_w", Workspace: "other", Worktree: orderHome, Status: statusWaiting}, 70)}
	setGroups(again)
	memo.apply("other", again)
	assert.Equal(t, "0"+inboxAt(5).Format(startLayout)+" agt_w", inboxKeys(again)["agt_w"])
}

func TestSidebarInboxMirrorsSessionsOnTop(t *testing.T) {
	t.Parallel()
	var memo inboxMemo
	infos := inboxInfos(30)
	memo.apply("ws", infos)
	var recs []record
	for _, info := range infos {
		if info.Kind == "" {
			recs = append(recs, info.record)
		}
	}
	children := childStatuses(recs, nil)
	var rows []sessionRow
	for _, rec := range recs {
		row := sessionRow{Rec: rec, Children: children[rec.ID]}
		if rec.Worktree == "/r/b" {
			row.Branch = "chore/awake-mac-shots"
		}
		rows = append(rows, row)
	}
	rows = append(rows, sessionRow{Rec: record{ID: "agt_n", Worktree: orderHome, Status: statusDone, CreatedAt: inboxT0, Run: &agentsapi.Run{ID: "run_1", Title: "Nightly"}}})
	view := func(inbox []inboxEntry) sdui.Node {
		return sidebarView(rows, "agt_b", nil, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup, "/r/b": "1"}, sidebarSearch{}, 0, sidebarPlus{}, inbox)
	}
	tree := nodesOf(view(inboxOf(infos)), "tree")[0]
	assert.Equal(t, sessionsTree, tree.Props["hold"])
	items := tree.Props["items"].([]sdui.TreeItem)
	require.GreaterOrEqual(t, len(items), 3)
	needs, open := items[0], items[1]
	assert.Equal(t, groupPrefix+inboxNeedsKey, needs.ID)
	assert.Equal(t, "4", needs.Detail)
	var mirrored []string
	for _, item := range needs.Children {
		mirrored = append(mirrored, item.MirrorOf)
		assert.Equal(t, mirrorPrefix+item.MirrorOf, item.ID)
		assert.Empty(t, item.Children)
		assert.Empty(t, item.Detail)
		assert.Equal(t, toneWarning, item.Tone)
	}
	assert.Equal(t, []string{"agt_p", "agt_b", runPrefix + "run_1", "agt_a"}, mirrored)
	assert.Equal(t, "chore · "+timeHelp(inboxAt(10), inboxAt(90)), needs.Children[1].Help)
	assert.Equal(t, "chore/awake-mac-shots", needs.Children[1].Caption)
	assert.Equal(t, &sdui.TreeBlock{Tone: toneWarning, Fill: true}, needs.Block)
	assert.Equal(t, &sdui.TreeBlock{Tone: toneWarning}, open.Block)
	assert.Equal(t, inboxCap, tree.Props["inboxCap"])
	assert.Equal(t, groupPrefix+inboxOpenKey, open.ID)
	require.Len(t, open.Children, 1)
	assert.Equal(t, "agt_o", open.Children[0].MirrorOf)
	assert.Equal(t, "m · 2 open", open.Children[0].Caption)
	assert.Equal(t, groupPrefix+orderHome, items[2].ID)
	home := findItem(items[2:], "agt_a")
	require.NotNil(t, home)
	assert.Equal(t, asksWord, home.Detail)
	assert.Empty(t, home.Tone)
	assert.Empty(t, home.DetailTone)
	assert.Empty(t, findItem(items[2:], "agt_o").Detail)
	assert.NotContains(t, shownSessions(items), mirrorPrefix+"agt_b")

	flat := nodesOf(view(nil), "tree")[0].Props["items"].([]sdui.TreeItem)
	assert.Nil(t, findItem(flat, groupPrefix+inboxNeedsKey))
}

func TestSidebarInboxCopiesARunOnce(t *testing.T) {
	t.Parallel()
	run := &agentsapi.Run{ID: "run_1", Title: "Nightly"}
	recs := []record{
		{ID: "agt_s1", Worktree: orderHome, Status: statusWaiting, Run: run},
		{ID: "agt_s2", Worktree: orderHome, Status: statusWaiting, Run: run},
		{ID: "agt_s3", Worktree: orderHome, Status: statusDone, OpenCount: 1, OpenSince: inboxAt(1), Run: run},
	}
	infos := make([]sessionInfo, 0, len(recs)+1)
	rows := make([]sessionRow, 0, len(recs))
	for i, rec := range recs {
		infos = append(infos, inboxInfo(rec, 10+i))
		rows = append(rows, sessionRow{Rec: infos[i].record})
	}
	infos = append(infos, runInfo("ws", runNeed{Run: "run_1", Title: "Nightly", Since: inboxAt(5)}))
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	tree := nodesOf(sidebarView(rows, "", nil, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]
	require.NoError(t, internalsdui.Validate(tree))
	items := tree.Props["items"].([]sdui.TreeItem)
	require.Equal(t, groupPrefix+inboxNeedsKey, items[0].ID)
	require.Len(t, items[0].Children, 1)
	assert.Equal(t, runPrefix+"run_1", items[0].Children[0].MirrorOf)
	assert.Nil(t, findItem(items, groupPrefix+inboxOpenKey))
}

func TestSidebarInboxDrawsAGateWaitingForTrustOnOneLine(t *testing.T) {
	t.Parallel()
	held := inboxInfo(record{ID: "agt_h", Worktree: orderHome, Status: statusRunning}, 0)
	infos := []sessionInfo{held, trustInfo("ws", trustNeed{Gate: "gt_1", Name: gateNameDone + "plans and specs", Point: gatePointTurn, Waits: 2, Since: inboxAt(5)})}
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	tree := nodesOf(sidebarView([]sessionRow{{Rec: held.record}}, "", nil, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]
	require.NoError(t, internalsdui.Validate(tree))

	got := tree.Props["items"].([]sdui.TreeItem)[0].Children

	assert.Equal(t, []sdui.TreeItem{{
		ID: mirrorPrefix + gatePrefix + "gt_1", MirrorOf: gatePrefix + "gt_1", Label: "plans and specs", Icon: gateDoneIcon, Tone: toneWarning,
		Badges: []sdui.HeaderBadge{{Text: "to trust", Tone: toneWarning}}, Help: "Graph changed · 2 waits", Activity: "agents:page/gate:gt_1",
	}}, got)
}

func TestSidebarNeedsYouIgnoresFold(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "agt_w", Worktree: orderHome, Status: statusWaiting},
		{ID: "agt_o", Worktree: orderHome, Status: statusDone, OpenCount: 1, OpenSince: inboxAt(1)},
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
	folded := map[string]bool{inboxNeedsKey: true, inboxOpenKey: true}
	tree := nodesOf(sidebarView(rows, "", folded, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]
	items := tree.Props["items"].([]sdui.TreeItem)
	needs, open := items[0], items[1]
	require.Equal(t, groupPrefix+inboxNeedsKey, needs.ID)
	assert.True(t, needs.Expanded)
	require.Len(t, needs.Children, 1)
	assert.Equal(t, "agt_w", needs.Children[0].MirrorOf)
	require.Equal(t, groupPrefix+inboxOpenKey, open.ID)
	assert.False(t, open.Expanded)
}

func TestCollapseOfNeedsYouIsNotStored(t *testing.T) {
	t.Parallel()
	p := &workspaceUI{collapsed: map[string]bool{}, folds: true}
	a := &app{host: scriptedHost(t, func(string, string) any { return nil }), ui: map[string]*workspaceUI{"ws": p}}
	for _, id := range []string{inboxNeedsKey, inboxOpenKey} {
		require.NoError(t, a.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws", Slot: sidebarSlot, Action: actCollapse, Value: json.RawMessage(strconv.Quote(groupPrefix + id))}))
	}
	assert.Equal(t, map[string]bool{inboxOpenKey: true}, p.collapsed)
}

func TestInboxCapsAtFourWithMore(t *testing.T) {
	t.Parallel()
	var infos []sessionInfo
	var rows []sessionRow
	for i := range 6 {
		info := inboxInfo(record{ID: fmt.Sprintf("agt_%d", i), Worktree: orderHome, Status: statusWaiting}, 10+i)
		infos = append(infos, info)
		rows = append(rows, sessionRow{Rec: info.record})
	}
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	needs := func(more map[string]bool) sdui.TreeItem {
		tree := nodesOf(sidebarView(rows, "", nil, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{inboxMore: more}, inboxOf(infos)), "tree")[0]
		require.NoError(t, internalsdui.Validate(tree))
		return tree.Props["items"].([]sdui.TreeItem)[0]
	}

	folded := needs(nil)
	assert.Equal(t, "6", folded.Detail)
	require.Len(t, folded.Children, inboxCap+1)
	assert.Equal(t, "agt_3", folded.Children[inboxCap-1].MirrorOf)
	assert.Equal(t, sdui.TreeItem{ID: inboxMoreKey + "needs", Label: "2 more", Icon: "chevron.down", Action: true, Muted: true, Thin: true}, folded.Children[inboxCap])

	open := needs(map[string]bool{"needs": true})
	require.Len(t, open.Children, 7)
	assert.Equal(t, "agt_5", open.Children[5].MirrorOf)
	assert.Equal(t, inboxFoldWord, open.Children[6].Label)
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
