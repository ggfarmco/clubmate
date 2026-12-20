package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func dockOf(t *testing.T, tree sdui.Node) []sdui.TreeDock {
	t.Helper()
	require.NoError(t, internalsdui.Validate(tree))
	dock, _ := nodesOf(tree, "tree")[0].Props["dock"].([]sdui.TreeDock)
	return dock
}

func findItem(items []sdui.TreeItem, id string) *sdui.TreeItem {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
		if found := findItem(items[i].Children, id); found != nil {
			return found
		}
	}
	return nil
}

func plusDock() sidebarPlus {
	return sidebarPlus{dock: []agentsapi.DockRow{{ID: dockService, Label: "Service", Detail: "0"}, {ID: dockGates, Label: "Gates", Detail: "1"}, {ID: dockGraphs, Label: "Graphs", Detail: "1"}},
		gates: []sdui.TreeItem{{ID: dockGateHelp, Label: gateHelpTitle}}, graphs: []sdui.TreeItem{{ID: dockGraphHelp, Label: "How graphs work"}, {ID: "graph:nightly", Label: "nightly", Open: "graph"}}}
}

func TestGatePageRefusesAgents(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry(), uiState: newUIState()}
	_, err := a.pageEvent(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws", Slot: mainSlot, NodeID: "lg_1/" + actGatePause, Action: actGatePause, Agent: true}, gatePrefix+"lg_1")
	assert.ErrorIs(t, err, errUserAction)
}

func TestRemoveBySelectionAlwaysConfirms(t *testing.T) {
	t.Parallel()
	now := time.Now()
	run := &agentsapi.Run{ID: "gr_1", Title: "Review gate"}
	ended := &agentsapi.RunRow{ID: "gr_1", State: runEnded, Detail: "approved", Home: homeGroup}
	rows := []sessionRow{
		{Rec: &record{ID: "agt_c", Worktree: "/r/a", Run: run, Title: "Coder", Status: statusDone, CreatedAt: now, UpdatedAt: now}, RunRow: ended},
		{Rec: &record{ID: "agt_x", Worktree: "/r/a", Title: "Solo", Status: statusDone, UpdatedAt: now}},
	}
	plus := plusDock()
	plus.gates = append(plus.gates, sdui.TreeItem{ID: gatePrefix + "lg_1", Label: "shop", Menu: gateRemoveMenu("Landing into main", "/src/shop")})
	plus.open = dockGates
	tree := sidebarView(rows, "", map[string]bool{}, now, "/r/a", nil, sidebarSearch{}, 0, plus, nil)
	require.NoError(t, internalsdui.Validate(tree))
	items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	removal := func(item *sdui.TreeItem) sdui.MenuEntry {
		require.NotNil(t, item)
		i := slices.IndexFunc(item.Menu, func(e sdui.MenuEntry) bool { return e.Key == removeKey })
		require.GreaterOrEqual(t, i, 0, item.ID)
		return item.Menu[i]
	}
	for _, entry := range []sdui.MenuEntry{removal(findItem(items, "agt_x")), removal(findItem(items, runPrefix+"gr_1")), removal(findItem(dockOf(t, tree)[1].Rows, gatePrefix+"lg_1"))} {
		assert.NotEmpty(t, entry.Confirm, entry.Action)
	}
}

func TestRunInTwoScopesKeepsIDsUnique(t *testing.T) {
	t.Parallel()
	now := time.Now()
	run := &agentsapi.Run{ID: "gr_1", Title: "Review gate"}
	rr := &agentsapi.RunRow{ID: "gr_1", State: runRunning, Detail: "turn 2", Home: homeGroup}
	rows := []sessionRow{
		{Rec: &record{ID: "agt_c", Worktree: "/r/wt", Run: run, Title: "Coder", Status: statusIdle, CreatedAt: now, UpdatedAt: now}, RunRow: rr},
		{Rec: &record{ID: "agt_r", Worktree: "/r/a", Run: run, Title: "Reviewer", Status: statusIdle, CreatedAt: now, UpdatedAt: now}, RunRow: rr},
		{Rec: &record{ID: "agt_t", Worktree: "/r/a", Run: run, Title: "Tester", Status: statusClosed, CreatedAt: now, UpdatedAt: now}, RunRow: rr},
	}
	tree := sidebarView(rows, "run:gr_1", map[string]bool{closedKey: false, expandPrefix + runPrefix + "gr_1": false}, now, "/r/a", nil, sidebarSearch{}, 0, plusDock(), nil)
	require.NoError(t, internalsdui.Validate(tree))
	items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	assert.NotNil(t, findItem(items, "run:gr_1"))
	assert.Equal(t, []string{"agt_c", "agt_r", "agt_t"}, shownSessions(items))
	assert.Equal(t, "gr_1", runOf("run:gr_1@2"))
	assert.Equal(t, foldKey("run:gr_1"), foldKey("run:gr_1@2"))
}

func TestDuplicateItemIDKeepsTreeValidAndOpensTheSession(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{
		{Rec: &record{ID: "own", Worktree: "/r", Title: "T own", Status: statusIdle, UpdatedAt: now}},
		{Rec: &record{ID: "own", Worktree: "/r/b", Title: "T own", Status: statusIdle, UpdatedAt: now}},
	}
	tree := sidebarView(rows, "own", nil, now, "/r", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))
	items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	repeat := findItem(items, "own"+dupMark+"2")
	require.NotNil(t, findItem(items, "own"))
	require.NotNil(t, repeat)
	value, err := json.Marshal(repeat.ID)
	require.NoError(t, err)
	id, err := treeItemID(pluginsdk.UIEvent{Action: actSelect, Value: value})
	require.NoError(t, err)
	assert.Equal(t, "own", id)
	assert.Equal(t, []string{"own"}, shownSessions(items))
}

func TestOpenQueueKeepsMainEventsOffAPage(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry(), uiState: newUIState()}
	p := a.workspaceState("ws")
	p.selected = gatePrefix + "lg_1"
	_, ok := a.shownPage("ws")
	assert.True(t, ok)
	p.queue = true
	_, ok = a.shownPage("ws")
	assert.False(t, ok)
}

func TestRunsGroupFollowsTheWorktreesAndUnfoldsWhileANodeNeedsYou(t *testing.T) {
	t.Parallel()
	now := time.Now()
	run := &agentsapi.Run{ID: "gr_1", Title: "Nightly"}
	rr := &agentsapi.RunRow{ID: "gr_1", State: runRunning, Detail: "turn 2", Home: homeGroup, ListGroupKey: runsListGroup}
	rows := []sessionRow{
		{Rec: &record{ID: "agt_n", Worktree: "/r/a", Run: run, Title: "Tidy", Status: statusRunning, CreatedAt: now, UpdatedAt: now}, RunRow: rr},
		{Rec: &record{ID: "agt_x", Worktree: "/r/a", Title: "Mine", Status: statusDone, CreatedAt: now.Add(time.Second), UpdatedAt: now}},
	}
	items := func(collapsed map[string]bool) []sdui.TreeItem {
		tree := sidebarView(rows, "", collapsed, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
		require.NoError(t, internalsdui.Validate(tree))
		return nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	}
	open := items(map[string]bool{})
	require.Len(t, open, 2)
	assert.Equal(t, []string{groupPrefix + "/r/a", groupPrefix + runsGroupKey}, []string{open[0].ID, open[1].ID})
	assert.Equal(t, []string{"agt_x"}, shownSessions(open[0].Children))
	assert.Equal(t, runsTitle, open[1].Label)
	assert.Equal(t, "1", open[1].Detail)
	assert.NotNil(t, findItem(open[1].Children, runPrefix+"gr_1"))

	folded := map[string]bool{runsGroupKey: true}
	assert.False(t, items(folded)[1].Expanded)
	rows[0].Rec.Status = statusWaiting
	assert.True(t, items(folded)[1].Expanded)
}

func TestCardSessionsGroupByTheirBoardOnTheMacAndThePhone(t *testing.T) {
	t.Parallel()
	now := time.Now()
	card := func(n int) *agentsapi.Card {
		return &agentsapi.Card{Board: "fb_1", BoardTitle: "Борда", ID: "fc_" + strconv.Itoa(n), Number: n}
	}
	recs := []*record{
		{ID: "agt_mine", Worktree: "/r/a", Title: "Mine", Status: statusDone, CreatedAt: now, UpdatedAt: now},
		{ID: "agt_c1", Worktree: "/r/a", Title: "#1 Analyst", Card: card(1), Status: statusRunning, CreatedAt: now.Add(time.Second), UpdatedAt: now},
		{ID: "agt_c2", Worktree: "/r/b", Title: "#2 Developer", Card: card(2), Status: statusRunning, CreatedAt: now.Add(2 * time.Second), UpdatedAt: now},
	}
	var rows []sessionRow
	var infos []sessionInfo
	for _, rec := range recs {
		rows = append(rows, sessionRow{Rec: rec})
		infos = append(infos, sessionInfo{record: rec})
	}

	tree := sidebarView(rows, "", map[string]bool{}, now, "/r/a", groupKeysOf(recs, "/r/a"), sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))
	items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	require.Len(t, items, 2)
	board := items[1]
	assert.Equal(t, []string{groupPrefix + "board:fb_1", "Борда", boardIcon, "2"}, []string{board.ID, board.Label, board.Icon, board.Detail})
	assert.Equal(t, []string{"agt_c1", "agt_c2"}, shownSessions(board.Children))

	setOrder(infos, "/r/a")
	setGroupLabels(infos, func(worktree string) string { return "main" })
	assert.Equal(t, homeListGroup, infos[0].ListGroupKey)
	assert.Equal(t, infos[1].ListGroupKey, infos[2].ListGroupKey)
	assert.True(t, strings.HasPrefix(infos[1].ListGroupKey, otherListGroup) && strings.HasSuffix(infos[1].ListGroupKey, " board:fb_1"))
	assert.Equal(t, []string{"main", "Борда", "Борда"}, []string{infos[0].ListGroupLabel, infos[1].ListGroupLabel, infos[2].ListGroupLabel})
	assert.Equal(t, []bool{false, true, true}, []bool{infos[0].ListGroupBoard, infos[1].ListGroupBoard, infos[2].ListGroupBoard})
}
