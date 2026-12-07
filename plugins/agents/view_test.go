package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/shortcuttest"
)

func nodesOf(n sdui.Node, typ string) []sdui.Node {
	var out []sdui.Node
	if n.Type == typ {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, nodesOf(c, typ)...)
	}
	return out
}

func texts(n sdui.Node) []string {
	var out []string
	for _, t := range nodesOf(n, "text") {
		out = append(out, t.Props["text"].(string))
	}
	return out
}

func rawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

func TestPickSessionViewOffersNewSession(t *testing.T) {
	t.Parallel()
	project := pickSessionView(false, setupState{State: setupOK}, false)
	home := pickSessionView(true, setupState{State: setupOK}, false)

	for _, n := range []sdui.Node{project, home} {
		require.Len(t, n.Children, 1)
		assert.Equal(t, actNew, n.Children[0].Props["action"])
		assert.Equal(t, newSessionText, n.Children[0].Props["label"])
		assert.Equal(t, "cmd+n", n.Children[0].Props["shortcut"])
		assert.Equal(t, pickIcon, n.Props["icon"])
		assert.Equal(t, true, n.Props["center"])
	}
	assert.Equal(t, pickSession, project.Props["text"])
	assert.Equal(t, homePickTitle, home.Props["title"])
	assert.Equal(t, homePickText, home.Props["text"])
}

func TestSidebarGroupsByWorktree(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{
		{Rec: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Title: "Refunds", Status: statusWaiting}, Activity: "go test", Branch: branchLabel("(detached 03a9ff5f)"), Detached: true},
		{Rec: record{ID: "agt_2", Worktree: "/r/b", Agent: agentClaude, Title: "Auth", Status: statusDone, UpdatedAt: now.Add(-12 * time.Minute)}, Notify: notifyMuted, Branch: "feat/auth"},
		{Rec: record{ID: "agt_3", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, UpdatedAt: now}},
		{Rec: record{ID: "agt_4", Worktree: "/r/b", Agent: agentClaude, Title: "Docs", Status: statusDone, Asks: true, UpdatedAt: now}},
		{Rec: record{ID: "agt_5", Worktree: "/r/c", lineage: lineage{ParentSession: "agt_gone"}, Agent: agentClaude, Status: statusClosed, UpdatedAt: now}},
	}
	tree := sidebarView(rows, "agt_2", nil, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))

	groups := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	require.Len(t, groups, 3)
	assert.Equal(t, []string{"detached · 03a9ff5f", "feat/auth", "Closed"}, []string{groups[0].Label, groups[1].Label, groups[2].Label})
	assert.Equal(t, "2", groups[2].Detail)
	assert.Equal(t, []bool{true, false}, []bool{groups[0].Faint, groups[1].Faint})
	assert.Equal(t, []string{"1", "2"}, []string{groups[0].Detail, groups[1].Detail})
	assert.Equal(t, []string{"middle", "middle"}, []string{groups[0].Truncate, groups[1].Truncate})
	a, b := groups[0].Children, groups[1].Children
	require.Len(t, a, 1)
	require.Len(t, b, 2)
	assert.Equal(t, []string{"agt_1", "agt_2", "agt_4"}, []string{a[0].ID, b[0].ID, b[1].ID})
	assert.Equal(t, groupPrefix+closedKey, groups[2].ID)
	assert.False(t, groups[2].Expanded)
	assert.Empty(t, groups[2].Children)
	assert.Equal(t, []string{"", ""}, []string{a[0].Detail, b[0].Detail})
	assert.Equal(t, "Muted\n"+timeHelp(rows[1].Rec.UpdatedAt, now), b[0].Help)
	assert.Equal(t, []string{"warning", ""}, []string{a[0].Tone, b[0].Tone})
	assert.Equal(t, []string{actNotifyNeeds, actNotifyMuted, actClose, actDelete}, menuActions(a[0].Menu))
}

func menuActions(menu []sdui.MenuEntry) []string {
	out := make([]string, len(menu))
	for i, m := range menu {
		out[i] = m.Action
	}
	return out
}

func TestSidebarExpandedClosedGroup(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{
		{Rec: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusDone, UpdatedAt: now}},
		{Rec: record{ID: "agt_2", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, UpdatedAt: now}},
		{Rec: record{ID: "agt_3", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, ClosedStatus: statusDone, UpdatedAt: now.Add(-time.Minute)}},
		{Rec: record{ID: "agt_4", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, ClosedStatus: statusError, UpdatedAt: now.Add(-2 * time.Minute)}},
	}
	tree := sidebarView(rows, "", map[string]bool{closedKey: false}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))

	items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	require.Len(t, items, 2)
	assert.Equal(t, "agt_1", items[0].ID)
	closed := items[1]
	assert.True(t, closed.Expanded)
	require.Len(t, closed.Children, 3)
	assert.Equal(t, "agt_2", closed.Children[0].ID)
	assert.Empty(t, closed.Children[0].Detail)
	assert.Equal(t, timeHelp(now, now), closed.Children[0].Help)
	assert.Equal(t, []string{actHandoff, actNotifyNeeds, actNotifyMuted, actDelete}, menuActions(closed.Children[0].Menu))
	var glyphs [][2]string
	for _, kid := range closed.Children {
		glyphs = append(glyphs, [2]string{kid.Icon, kid.Tone})
	}
	assert.Equal(t, [][2]string{{"archivebox", ""}, {"checkmark.circle", ""}, {"xmark.circle", ""}}, glyphs)
}

func TestSidebarBranchRowWhenTheOnlyWorktreeIsNotTheWindows(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{{Rec: record{ID: "agt_1", Worktree: "/r/b", Agent: agentClaude, Status: statusDone, UpdatedAt: now}, Branch: "feat/b"}}

	items := nodesOf(sidebarView(rows, "", nil, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil), "tree")[0].Props["items"].([]sdui.TreeItem)
	require.Len(t, items, 1)
	assert.Equal(t, "feat/b", items[0].Label)
	assert.Equal(t, "agt_1", items[0].Children[0].ID)
}

func TestSidebarClosedShowsNewestWithWorktreeAndMore(t *testing.T) {
	t.Parallel()
	now := time.Now()
	var rows []sessionRow
	for i, wt := range []string{"/r/a", "/r/b", "/r/a", "/r/c", "/r/a"} {
		rows = append(rows, sessionRow{Rec: record{ID: fmt.Sprintf("agt_%d", i), Worktree: wt, Agent: agentClaude, Status: statusClosed, UpdatedAt: now.Add(time.Duration(i) * time.Minute)}, Branch: map[string]string{"/r/a": "main", "/r/b": "docs/design-brief"}[wt]})
	}
	for i := range 26 {
		rows = append(rows, sessionRow{Rec: record{ID: fmt.Sprintf("agt_old%d", i), Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, UpdatedAt: now.Add(-time.Duration(i+1) * time.Hour)}, Branch: "main"})
	}

	closed := nodesOf(sidebarView(rows, "agt_0", map[string]bool{closedKey: false}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil), "tree")[0].Props["items"].([]sdui.TreeItem)[0]
	assert.Equal(t, []string{"Closed", "31"}, []string{closed.Label, closed.Detail})
	var got [][2]string
	var actions []bool
	for _, item := range closed.Children {
		got = append(got, [2]string{item.ID, cmp.Or(item.Detail, item.Label)})
		actions = append(actions, item.Action)
	}
	assert.Equal(t, [][2]string{{"agt_4", "main"}, {"agt_3", "c"}, {"agt_2", "main"}, {"agt_0", "main"}, {moreID, "Show 25 more · 27 left"}}, got)
	assert.True(t, closed.Action)
	assert.Equal(t, []bool{false, false, false, false, true}, actions)
}

func TestSidebarOlderGroupFollowsClosedFoldedWithItsUnitCount(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{
		{Rec: record{ID: "agt_open", Worktree: "/r/a", Agent: agentClaude, Status: statusDone, UpdatedAt: now}},
		{Rec: record{ID: "agt_c", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, UpdatedAt: now}},
		{Rec: record{ID: "agt_o0", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, UpdatedAt: now.Add(-96 * time.Hour)}, Older: true},
		{Rec: record{ID: "agt_o1", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, UpdatedAt: now.Add(-99 * time.Hour)}, Older: true},
		{Rec: record{ID: "agt_o1k", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, ParentSession: "agt_o1", UpdatedAt: now.Add(-90 * time.Hour)}, Older: true},
	}
	plus := sidebarPlus{older: olderSide{count: 7, left: 5, rank: map[string]int{"agt_o1": 0, "agt_o0": 1}}}
	view := func(collapsed map[string]bool) []sdui.TreeItem {
		return nodesOf(sidebarView(rows, "", collapsed, now, "/r/a", nil, sidebarSearch{}, 0, plus, nil), "tree")[0].Props["items"].([]sdui.TreeItem)
	}

	items := view(nil)
	assert.Equal(t, []string{"agt_open", groupPrefix + closedKey, groupPrefix + olderKey}, ids(items))
	assert.Equal(t, "1", items[1].Detail)
	assert.Equal(t, []string{"Older", "7", olderIcon}, []string{items[2].Label, items[2].Detail, items[2].Icon})
	assert.False(t, items[2].Expanded)
	assert.Empty(t, items[2].Children)

	open := view(map[string]bool{olderKey: false})[2]
	assert.Equal(t, []string{"agt_o1", "agt_o0", olderMoreID}, ids(open.Children))
	assert.Equal(t, "Show 5 more", open.Children[2].Label)
}

func TestOlderSidebarPagesNewestUnitsFirstAndAddsTheSelectedUnit(t *testing.T) {
	t.Parallel()
	now := time.Now()
	var infos []sessionInfo
	for i := range 10 {
		root, kid := fmt.Sprintf("agt_r%d", i), fmt.Sprintf("agt_k%d", i)
		at := now.Add(-time.Duration(100+i) * time.Hour)
		rootAt := at
		if i == 1 {
			rootAt = now.Add(-200 * time.Hour)
		}
		infos = append(infos,
			sessionInfo{record: record{ID: root, Worktree: "/r/a", UpdatedAt: rootAt}, Older: true, olderRoot: root},
			sessionInfo{record: record{ID: kid, ParentSession: root, Worktree: "/r/a", UpdatedAt: at}, Older: true, olderRoot: root},
		)
	}
	infos = append(infos, sessionInfo{record: record{ID: "agt_h8", Worktree: "/r/a", UpdatedAt: now.Add(-108 * time.Hour)}, Hidden: true, Older: true, olderRoot: "agt_r8"})

	for selected, root := range map[string]string{"agt_k9": "agt_r9", "agt_h8": "agt_r8"} {
		side, show := olderSidebar(olderUnitsOf(infos), selected, closedShown)
		assert.Equal(t, map[string]int{"agt_r0": 0, "agt_r1": 1, "agt_r2": 2, root: side.rank[root]}, side.rank, selected)
		assert.Equal(t, [3]int{10, 6, 4}, [3]int{side.count, side.left, len(side.rank)}, selected)
		assert.True(t, show[selected] && show[root] && show["agt_k1"], selected)
		assert.False(t, show["agt_r3"], selected)
	}
}

func TestDoneAsksWhenLastAgentMessageIsQuestion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		texts []string
		want  string
	}{
		{[]string{"Делаем?"}, "Делаем?"},
		{[]string{"Делаем?**\n\n"}, "Делаем?"},
		{[]string{"Tests pass. Ship it? Or wait for review?"}, "Or wait for review?"},
		{[]string{"Plan:\n- **Add retries to the charge step?**"}, "Add retries to the charge step?"},
		{[]string{"Готово."}, ""},
		{[]string{"Делаем?", "Сделал."}, ""},
		{nil, ""},
	} {
		s := &session{}
		for _, text := range tc.texts {
			s.entries = append(s.entries, &entry{Kind: entryAgent, Text: text}, &entry{Kind: entryTool})
		}
		s.setStatusLocked(statusDone, "")
		assert.Equal(t, tc.want, s.rec.Question, tc.texts)
		assert.Equal(t, tc.want != "", s.rec.Asks, tc.texts)
		s.setStatusLocked(statusIdle, "")
		assert.False(t, s.rec.Asks)
		assert.Empty(t, s.rec.Question)
	}
}

func TestPermissionSummaryPrefersCommand(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 31, 9, 41, 0, 0, time.UTC)
	for _, tc := range []struct {
		call string
		want pendingSummary
	}{
		{`{"title":"Run tests","kind":"execute","rawInput":{"command":"go test ./...\necho done"}}`, pendingSummary{Kind: "permission", Text: "go test ./...", Tool: "execute", At: at}},
		{`{"title":"Edit cart.go","kind":"edit","rawInput":{"file_path":"cart.go"}}`, pendingSummary{Kind: "permission", Text: "Edit cart.go", Tool: "edit", At: at}},
	} {
		s := &session{perms: map[string]*pendingPermission{"permission-2": {at: at}}}
		s.entries = []*entry{{Kind: entryPermission, ID: "permission-1", ToolCall: json.RawMessage(`{"title":"Answered"}`)}, {Kind: entryPermission, ID: "permission-2", ToolCall: json.RawMessage(tc.call)}}
		assert.Equal(t, &tc.want, s.permissionSummary())
	}
}

func TestSidebarNestsChildren(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{
		{Rec: record{ID: "agt_c", Worktree: "/r/b", lineage: lineage{ParentSession: "agt_p"}, Agent: agentClaude, Status: statusDone, Asks: true, UpdatedAt: now}},
		{Rec: record{ID: "agt_d", Worktree: "/r/a", lineage: lineage{ParentSession: "agt_p"}, Agent: agentClaude, Status: statusClosed, UpdatedAt: now}},
		{Rec: record{ID: "agt_p", Worktree: "/r/a", Agent: agentClaude, Status: statusDone, UpdatedAt: now}},
	}

	folded := nodesOf(sidebarView(rows, "", map[string]bool{}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil), "tree")[0].Props["items"].([]sdui.TreeItem)[0]
	assert.True(t, folded.HasChildren)
	assert.False(t, folded.Expanded)
	assert.Empty(t, folded.Children)
	assert.Equal(t, "session", folded.Open, "↩ on a parent session opens it instead of folding it")
	assert.True(t, folded.KeepFolded, "opening a parent session leaves its children folded")

	tree := sidebarView(rows, "agt_c", map[string]bool{"s:agt_p": false}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))

	items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	require.Len(t, items, 1)
	parent := items[0]
	assert.True(t, parent.Expanded)
	require.Len(t, parent.Children, 2)
	assert.Equal(t, []string{"agt_c", "agt_d"}, []string{parent.Children[0].ID, parent.Children[1].ID})
}

func TestSidebarNestsGraphRunSessions(t *testing.T) {
	t.Parallel()
	now := time.Now()
	run := &agentsapi.Run{ID: "gr_1", Title: "Review loop"}
	rows := []sessionRow{
		{Rec: record{ID: "agt_r", Worktree: "/r/a", Run: run, Title: "Review loop · Reviewer", Status: statusIdle, CreatedAt: now, UpdatedAt: now}},
		{Rec: record{ID: "agt_x", Worktree: "/r/a", Title: "Solo", Status: statusDone, UpdatedAt: now}},
		{Rec: record{ID: "agt_c", Worktree: "/r/a", Run: run, Title: "Review loop · Coder", Status: statusWaiting, CreatedAt: now.Add(-time.Second)}},
		{Rec: record{ID: "agt_k", Worktree: "/r/a", lineage: lineage{ParentSession: "agt_p"}, Run: &agentsapi.Run{ID: "gr_2", Title: "Fix"}, Title: "Fix · Tester", Status: statusRunning}},
		{Rec: record{ID: "agt_p", Worktree: "/r/a", Title: "Boss", Status: statusDone, UpdatedAt: now}},
	}
	tree := sidebarView(rows, "", map[string]bool{"s:agt_p": false}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))

	wt := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	require.Len(t, wt, 3)
	loop := wt[0]
	assert.Equal(t, runPrefix+"gr_1", loop.ID)
	assert.Equal(t, []string{"Review loop", "", "Coder needs you", graphIcon}, []string{loop.Label, loop.Detail, loop.Help, loop.Icon})
	assert.True(t, loop.Expanded)
	require.Len(t, loop.Children, 2)
	assert.Equal(t, []string{"Coder", "Reviewer"}, []string{loop.Children[0].Label, loop.Children[1].Label})
	assert.Equal(t, []string{"agt_x", "agt_p"}, []string{wt[1].ID, wt[2].ID})

	fix := wt[2].Children
	require.Len(t, fix, 1)
	assert.Equal(t, runPrefix+"gr_2", fix[0].ID)
	assert.Equal(t, []string{"", statusLabels[statusRunning]}, []string{fix[0].Detail, fix[0].Help})
	assert.Equal(t, "Tester", fix[0].Children[0].Label)

	folded := nodesOf(sidebarView(rows, "", map[string]bool{expandPrefix + runPrefix + "gr_1": true}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil), "tree")[0].Props["items"].([]sdui.TreeItem)
	assert.Empty(t, folded[0].Children)
}

func TestRunningActivityElapsed(t *testing.T) {
	t.Parallel()
	now := time.Now()
	row := sessionRow{Rec: record{ID: "agt_1", Status: statusRunning}, Activity: "go test", Started: now.Add(-4 * time.Minute)}

	assert.Equal(t, "4 min · go test", activity(row, now))
	assert.Equal(t, "<1 min · go test", activity(sessionRow{Rec: row.Rec, Activity: row.Activity, Started: now.Add(-10 * time.Second)}, now))
	assert.Equal(t, "2 h 5 min", activity(sessionRow{Rec: row.Rec, Started: now.Add(-125 * time.Minute)}, now))
}

func TestCommandActivityHidesTheCommand(t *testing.T) {
	t.Parallel()
	tool := func(fields map[string]any) map[string]json.RawMessage {
		out := map[string]json.RawMessage{}
		for k, v := range fields {
			out[k], _ = json.Marshal(v)
		}
		return out
	}

	assert.Equal(t, "Editing reserve.go", toolActivityTitle(tool(map[string]any{"kind": "edit", "title": "Editing reserve.go"})))
	assert.Equal(t, "Run the tests", toolActivityTitle(tool(map[string]any{"kind": "execute", "title": "`go test ./...`", "rawInput": map[string]any{"command": "go test ./...", "description": "Run the tests"}})))
	assert.Equal(t, commandActivity, toolActivityTitle(tool(map[string]any{"kind": "execute", "title": "`go test ./...`", "rawInput": map[string]any{"command": "go test ./..."}})))
}

func TestAutoClosedActivity(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rec := record{ID: "agt_1", Status: statusClosed, UpdatedAt: now.Add(-2 * time.Hour)}

	assert.Equal(t, "2 h ago", activity(sessionRow{Rec: rec}, now))
	rec.AutoClosed = true
	assert.Equal(t, "auto", activity(sessionRow{Rec: rec}, now))
}

func TestTickerRefreshesElapsedWhileRunning(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Unix(0, 0)}
	row := sessionRow{Rec: record{ID: "agt_1", Status: statusRunning}, Started: clock.Now()}
	var details []string
	var tick *ticker
	tick = newTicker(clock, tickEvery, func() {
		details = append(details, activity(row, clock.Now()))
		tick.arm()
	})

	tick.arm()
	clock.advance(tickEvery)
	clock.advance(tickEvery)
	tick.stop()
	clock.advance(tickEvery)
	tick.fire()

	assert.Equal(t, []string{"<1 min", "1 min"}, details)
}

func TestChildHeaderAndAgentMessage(t *testing.T) {
	t.Parallel()
	v := transcriptView{Session: record{ID: "agt_c", Worktree: "/r", Agent: agentClaude, Status: statusDone, lineage: lineage{ParentSession: "agt_p"}}}
	v.Entries = []*entry{{Kind: entryUser, ID: "prompt-1", Turn: 1, Text: "do it", From: "agt_p"}, {Kind: entryUser, ID: "prompt-2", Turn: 2, Text: "again", From: unknownCaller}}

	tree := mainView(screen{View: v, Parent: "Orchestrator", FromTitles: map[string]string{"agt_p": "Orchestrator"}, Composer: "agt_c/composer/0"})
	require.NoError(t, internalsdui.Validate(tree))

	var link []sdui.Node
	for _, b := range nodesOf(tree, "button") {
		if b.Props["action"] == actSelectParent {
			link = append(link, b)
		}
	}
	require.Len(t, link, 1)
	assert.Equal(t, "from Orchestrator", link[0].Props["label"])
	msgs := nodesOf(tree, "message")
	require.Len(t, msgs, 2)
	assert.Equal(t, "Orchestrator", msgs[0].Props["from"])
	assert.Equal(t, "another agent", msgs[1].Props["from"])
}

func TestVoicePromptRendersHeard(t *testing.T) {
	t.Parallel()
	text := `{"utterance":"vu_1","heard":"открой бэклог","context":{"section":"agents"}}`
	v := transcriptView{Session: record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, Status: statusDone}, Entries: []*entry{{Kind: entryUser, ID: "prompt-1", Turn: 1, Text: text, Voice: &voicePrompt{Heard: "открой бэклог", Utterance: "vu_1"}}}}

	tree := mainView(screen{View: v, Composer: "agt_1/composer/0"})

	require.NoError(t, internalsdui.Validate(tree))
	msgs := nodesOf(tree, "message")
	require.Len(t, msgs, 1)
	assert.Equal(t, "открой бэклог", msgs[0].Props["heard"])
	assert.Equal(t, text, msgs[0].Props["text"])
}

func windowedView(turns int) transcriptView {
	v := transcriptView{Session: record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, Status: statusDone}}
	for turn := 1; turn <= turns; turn++ {
		addWindowTurn(&v, turn)
	}
	return v
}

func addWindowTurn(v *transcriptView, turn int) {
	n := strconv.Itoa(turn)
	v.Turns = append(v.Turns, turnInfo{Turn: turn, CheckpointSha: "sha" + n, StopReason: "end_turn"})
	v.Entries = append(v.Entries, &entry{Kind: entryUser, ID: "prompt-" + n, Turn: turn, Text: "p" + n})
	for k := range 3 {
		v.Entries = append(v.Entries, &entry{Kind: entryTool, ID: "t" + n + "-" + strconv.Itoa(k), Turn: turn, Tool: map[string]json.RawMessage{"title": json.RawMessage(`"ls"`), "kind": json.RawMessage(`"execute"`), "status": json.RawMessage(`"completed"`)}})
	}
	v.Entries = append(v.Entries, &entry{Kind: entryAgent, ID: "m" + n, Turn: turn, Text: "a" + n})
}

type windowShot struct {
	first   sdui.Node
	earlier string
	rows    int
	ids     map[string]string
	landed  string
}

func renderWindow(t *testing.T, v transcriptView, st *sessionUI) windowShot {
	t.Helper()
	sc := screen{View: v, Composer: "agt_1/composer/0"}
	shown := openItemsLast(v.Entries)
	rows := windowRows(sc, shown, turnNotes(v))
	first, landed := st.window.resolve(rows, st.anchor != "")
	sc.WindowFirst = first
	tree := mainView(sc)
	require.NoError(t, internalsdui.Validate(tree))
	tr := nodesOf(tree, "transcript")[0]
	shot := windowShot{ids: map[string]string{}}
	if landed >= 0 {
		shot.landed = rowNodeID(sc, shown, rows, landed)
	}
	run := false
	for _, c := range tr.Children {
		if c.Props["action"] == actShowEarlier {
			shot.earlier = c.Props["label"].(string)
			continue
		}
		if shot.first.Type == "" {
			shot.first = c
		}
		tool := c.Type == "toolCard"
		if !tool || !run {
			shot.rows++
		}
		run = tool
		if text, ok := c.Props["text"].(string); ok {
			shot.ids[text] = c.ID
		}
	}
	return shot
}

func TestTranscriptWindowShowsTheLastRowsAndPagesEarlier(t *testing.T) {
	t.Parallel()
	v := windowedView(100)
	st := &sessionUI{}

	shot := renderWindow(t, v, st)
	assert.Equal(t, 60, shot.rows)
	assert.Equal(t, "Show 100 earlier · 240 left", shot.earlier)
	assert.Equal(t, "p81", shot.first.Props["text"])

	st.window.showEarlier()
	shot = renderWindow(t, v, st)
	assert.Equal(t, 160, shot.rows)
	assert.Equal(t, "Show 100 earlier · 140 left", shot.earlier)
	assert.Equal(t, "agt_1/msg/agent/m47", shot.landed)
	assert.Equal(t, "agt_1/msg/user/prompt-81", shot.ids["p81"])

	st.window.showEarlier()
	shot = renderWindow(t, v, st)
	assert.Equal(t, "Show 40 earlier", shot.earlier)

	st.window.showEarlier()
	shot = renderWindow(t, v, st)
	assert.Equal(t, 300, shot.rows)
	assert.Empty(t, shot.earlier)
	assert.Equal(t, "p1", shot.first.Props["text"])
}

func TestTranscriptWindowKeepsItsRowsUntilAPageGrewBelow(t *testing.T) {
	t.Parallel()
	v := windowedView(10)
	st := &sessionUI{}
	assert.Equal(t, 30, renderWindow(t, v, st).rows)

	for turn := 11; turn <= 42; turn++ {
		addWindowTurn(&v, turn)
	}
	shot := renderWindow(t, v, st)
	assert.Equal(t, 126, shot.rows)
	assert.Equal(t, "p1", shot.first.Props["text"])

	addWindowTurn(&v, 43)
	addWindowTurn(&v, 44)
	st.anchor = "agt_1/msg/user/prompt-2"
	assert.Equal(t, "p1", renderWindow(t, v, st).first.Props["text"])

	st.anchor = ""
	shot = renderWindow(t, v, st)
	assert.Equal(t, 60, shot.rows)
	assert.Equal(t, "p25", shot.first.Props["text"])
}

func TestTranscriptWindowWidensToAnAsideOrigin(t *testing.T) {
	t.Parallel()
	v := windowedView(100)
	st := &sessionUI{}
	renderWindow(t, v, st)

	st.window.reveal = asideReveal(asideAnchor{Message: "m70"}, "")
	shot := renderWindow(t, v, st)
	assert.Equal(t, "agt_1/msg/agent/m70", shot.ids["a70"])
	assert.Equal(t, "a70", shot.first.Props["text"])
}

func TestTranscriptWindowWidensToARevealedTurn(t *testing.T) {
	t.Parallel()
	v := windowedView(100)
	st := &sessionUI{}
	renderWindow(t, v, st)

	st.window.reveal = entryKey(v.Entries[slices.IndexFunc(v.Entries, func(en *entry) bool { return en.ID == "prompt-5" })])
	shot := renderWindow(t, v, st)
	assert.Equal(t, "p5", shot.first.Props["text"])
	assert.Equal(t, "Show 12 earlier", shot.earlier)
}

func TestPlanOnly(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"## Plan\n\n1. Read\n2. Edit\n":             true,
		"**Plan:**\n- [ ] Read\n  - nested\n- Edit": true,
		"1) Read\n2) Edit":                          true,
		"Plan\n":                                    true,
		"I'll do this:\n\n1. Read\n2. Edit":         false,
		"## Plan for the fix\n1. Read":              false,
		"1. Read\n\nThen I'll run the tests.":       false,
		"- Read\n## Plan":                           false,
	} {
		assert.Equal(t, want, planOnly(text), text)
	}
}

func TestPlanOnlyMessageFoldsIntoFollowingPlan(t *testing.T) {
	t.Parallel()
	plan := rawJSON(t, map[string]any{"sessionUpdate": "plan", "entries": []map[string]string{{"content": "Read", "status": "completed"}, {"content": "Edit", "status": "pending"}}})
	v := transcriptView{Session: record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, Status: statusDone}}
	v.Entries = []*entry{
		{Kind: entryUser, ID: "prompt-1", Turn: 1, Text: "go"},
		{Kind: entryAgent, ID: "m1", Turn: 1, Text: "## Plan\n1. Read\n2. Edit"},
		{Kind: entryPlan, ID: "plan-1", Turn: 1, Plan: plan},
		{Kind: entryAgent, ID: "m2", Turn: 1, Text: "1. Read\n2. Edit"},
		{Kind: entryUser, ID: "prompt-2", Turn: 2, Text: "again"},
		{Kind: entryAgent, ID: "m3", Turn: 2, Text: "1. Read\n2. Edit"},
		{Kind: entryThought, ID: "t3", Turn: 2, Text: "hm"},
		{Kind: entryPlan, ID: "plan-2", Turn: 2, Plan: plan},
	}
	tree := mainView(screen{View: v, Composer: "agt_1/composer/0"})
	require.NoError(t, internalsdui.Validate(tree))

	var agent []string
	for _, m := range nodesOf(tree, "message") {
		if m.Props["role"] == entryAgent {
			agent = append(agent, m.ID)
		}
	}
	assert.Equal(t, []string{"agt_1/msg/agent/m2", "agt_1/msg/agent/m3"}, agent)
	assert.Len(t, nodesOf(tree, "plan"), 2)
}

func TestInstallingNotice(t *testing.T) {
	t.Parallel()
	v := transcriptView{Session: record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, Status: statusIdle}}
	tree := mainView(screen{View: v, Installing: true, Composer: "agt_1/composer/0"})
	require.NoError(t, internalsdui.Validate(tree))

	var texts []string
	for _, n := range nodesOf(tree, "text") {
		texts = append(texts, n.Props["text"].(string))
	}
	assert.Contains(t, texts, "Installing Claude adapter…")
}

func TestHugeToolOutputRendersTruncated(t *testing.T) {
	t.Parallel()
	output := strings.Repeat(strings.Repeat("x", 99)+"\n", 50_000)
	tool := map[string]json.RawMessage{
		"title":    rawJSON(t, "go test ./..."),
		"kind":     rawJSON(t, "execute"),
		"status":   rawJSON(t, "completed"),
		"rawInput": rawJSON(t, map[string]string{"command": "go test ./..."}),
		"content":  rawJSON(t, []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": output}}}),
	}
	v := transcriptView{
		Session: record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, Status: statusDone},
		Entries: []*entry{{Kind: entryTool, ID: "call-1", Turn: 1, Tool: tool}},
	}
	card := func(expanded map[string]bool) sdui.Node {
		tree := mainView(screen{View: v, Expanded: expanded, Composer: "agt_1/composer/0"})
		require.NoError(t, internalsdui.Validate(tree))
		cards := nodesOf(tree, "toolCard")
		require.Len(t, cards, 1)
		return cards[0]
	}

	c := card(nil)
	body := c.Props["body"].(sdui.ToolBody).Text
	assert.Equal(t, "terminal", c.Props["body"].(sdui.ToolBody).Format)
	assert.True(t, strings.HasPrefix(body, "$ go test ./...\n"))
	assert.LessOrEqual(t, len(body), bodyBytes)
	assert.LessOrEqual(t, strings.Count(body, "\n")+1, bodyLines)
	assert.Equal(t, true, c.Props["truncated"])
	actions := c.Props["actions"].([]sdui.CardAction)
	assert.Equal(t, actShowAll, actions[len(actions)-1].Action)

	full := card(map[string]bool{"call-1": true}).Props["body"].(sdui.ToolBody).Text
	assert.Greater(t, len(full), bodyBytes)
	assert.LessOrEqual(t, len(full), expandedBytes)
}

func TestOpenOutputOnlyWhenBodyWouldScroll(t *testing.T) {
	t.Parallel()
	execute := func(lines int) map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"kind":    rawJSON(t, "execute"),
			"status":  rawJSON(t, "completed"),
			"content": rawJSON(t, []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": strings.Repeat("line\n", lines)}}}),
		}
	}
	v := transcriptView{
		Session: record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, Status: statusDone},
		Entries: []*entry{{Kind: entryTool, ID: "short", Turn: 1, Tool: execute(scrollLines)}, {Kind: entryTool, ID: "long", Turn: 1, Tool: execute(scrollLines + 1)}},
	}
	cards := nodesOf(mainView(screen{View: v, Composer: "agt_1/composer/0"}), "toolCard")
	require.Len(t, cards, 2)
	opens := func(c sdui.Node) bool {
		actions, _ := c.Props["actions"].([]sdui.CardAction)
		return slices.ContainsFunc(actions, func(a sdui.CardAction) bool { return a.Action == actOpenOutput })
	}
	assert.False(t, opens(cards[0]))
	assert.True(t, opens(cards[1]))
}

func TestToolPathsRelativeToWorktree(t *testing.T) {
	t.Parallel()
	tool := map[string]json.RawMessage{
		"title":   rawJSON(t, "Edit `/r/a/pkg/x.go`"),
		"kind":    rawJSON(t, "edit"),
		"status":  rawJSON(t, "completed"),
		"content": rawJSON(t, []map[string]any{{"type": "diff", "path": "/r/a/pkg/x.go", "oldText": "one\n", "newText": "two\n"}}),
	}
	v := transcriptView{
		Session: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusWaiting},
		Entries: []*entry{
			{Kind: entryTool, ID: "call-1", Turn: 1, Tool: tool},
			{Kind: entryPermission, ID: "perm-1", Turn: 1, ToolCall: rawJSON(t, map[string]string{"title": "Edit `/r/a/pkg/x.go`", "kind": "edit"})},
		},
	}
	tree := mainView(screen{View: v, Composer: "agt_1/composer/0"})
	require.NoError(t, internalsdui.Validate(tree))

	card := nodesOf(tree, "toolCard")[0]
	assert.Equal(t, "Edit `pkg/x.go`", card.Props["title"])
	assert.True(t, strings.HasPrefix(card.Props["body"].(sdui.ToolBody).Text, "--- a/pkg/x.go\n+++ b/pkg/x.go\n"))
	assert.Equal(t, "Claude wants to edit `pkg/x.go`", nodesOf(tree, "permissionCard")[0].Props["text"])
}

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	at   time.Time
	f    func()
	dead bool
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	tm := &fakeTimer{at: c.now.Add(d), f: f}
	c.timers = append(c.timers, tm)
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		live := !tm.dead
		tm.dead = true
		return live
	}
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []*fakeTimer
	rest := c.timers[:0]
	for _, tm := range c.timers {
		switch {
		case tm.dead:
		case !tm.at.After(c.now):
			tm.dead = true
			due = append(due, tm)
		default:
			rest = append(rest, tm)
		}
	}
	c.timers = rest
	c.mu.Unlock()
	for _, tm := range due {
		tm.f()
	}
}

func TestRenderThrottle(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Unix(0, 0)}
	var renders, lastRender int
	th := newThrottle(clock, renderEvery, func() {
		renders++
		lastRender = renders
	})
	for range 200 {
		th.kick()
		clock.advance(5 * time.Millisecond)
	}
	assert.LessOrEqual(t, renders, 12)

	before := renders
	th.kick()
	clock.advance(renderEvery)
	assert.Equal(t, before+1, lastRender)
}

func TestConfigPickers(t *testing.T) {
	t.Parallel()
	var configs []acp.SessionConfigOption
	require.NoError(t, json.Unmarshal([]byte(`[
		{"id":"mode","name":"Mode","category":"mode","type":"select","currentValue":"plan","options":[{"value":"plan","name":"Plan"}]},
		{"id":"model","name":"Model","category":"model","type":"select","currentValue":"opus","options":[{"group":"claude","name":"Claude","options":[{"value":"sonnet","name":"Sonnet 5"},{"value":"opus","name":"Opus 5.5"}]}]},
		{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"high","options":[{"value":"high","name":"High"}]}
	]`), &configs))
	v := transcriptView{Session: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusIdle}, Configs: configs}
	tree := mainView(screen{View: v, Composer: "agt_1/composer/0", Advisor: "opus", Branch: "feat/a"})
	require.NoError(t, internalsdui.Validate(tree))

	got := nodesOf(tree, "composer")[0].Props["pickers"].([]sdui.Picker)
	require.Len(t, got, 6)
	assert.Equal(t, sdui.Picker{ID: "model", Title: "Model", Help: "Model", Value: "opus", Options: []sdui.Option{{Value: "sonnet", Label: "Sonnet 5"}, {Value: "opus", Label: "Opus 5.5"}}, Section: sdui.ChipMenuModel}, got[0])
	assert.Equal(t, []string{sdui.ChipMenuModel, sdui.ChipMenuFinish, sdui.ChipMenuFinish, sdui.ChipMenuFinish, sdui.ChipMenuFinish}, []string{got[1].Section, got[2].Section, got[3].Section, got[4].Section, got[5].Section})
	assert.Equal(t, []string{"Effort", "Advisor", "Finish", "Handoff", "AFK"}, []string{got[1].Title, got[2].Title, got[3].Title, got[4].Title, got[5].Title})
	assert.Equal(t, []string{"opus", "ask", "off", "false"}, []string{got[2].Value, got[3].Value, got[4].Value, got[5].Value})

	v.Session.ParentSession = "agt_0"
	child := nodesOf(mainView(screen{View: v, Composer: "agt_1/composer/0", Advisor: "opus"}), "composer")[0].Props["pickers"].([]sdui.Picker)
	assert.Equal(t, sdui.Picker{ID: advisorID, Title: "Advisor", Help: advisorHelp, Value: "opus", Options: child[len(child)-1].Options, Section: sdui.ChipMenuOptions}, child[len(child)-1])
}

func TestComposerChipPartsOpenTheirOwnListsAndAmberTheSetOptions(t *testing.T) {
	t.Parallel()
	var configs []acp.SessionConfigOption
	require.NoError(t, json.Unmarshal([]byte(`[
		{"id":"model","name":"Model","category":"model","type":"select","currentValue":"opus","options":[{"value":"sonnet","name":"Sonnet 5"},{"value":"opus","name":"Opus 5.5"}]},
		{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"high","options":[{"value":"high","name":"High"}]},
		{"id":"fast","name":"Fast","type":"boolean","currentValue":true},
		{"id":"thinking","name":"Thinking","type":"boolean","currentValue":false}
	]`), &configs))
	v := transcriptView{
		Session: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusIdle, Mode: "plan", Finish: finishMerge},
		Modes:   []acp.SessionMode{{ID: "default", Name: "Default"}, {ID: "plan", Name: "Plan"}},
		Configs: configs,
	}
	sc := screen{View: v, Composer: "agt_1/composer/0", Defaults: sessionDefaults{Mode: "default", Configs: map[string]string{"model": "sonnet", "effort": "high", "thinking": "true"}, Finish: finishMerge}}
	tree := mainView(sc)
	require.NoError(t, internalsdui.Validate(tree))
	assert.Equal(t, []sdui.ComposerChipPart{
		{Text: "Claude", Title: agentTitle, Help: agentHelp},
		{Text: "Plan", Title: modeTitle, Menu: sdui.ChipMenuMode, Help: modeHelp, NonDefault: true},
		{Text: "Opus 5.5 · High", Title: modelTitle, Menu: sdui.ChipMenuModel, Help: "As Claude reported them in this session.", NonDefault: true},
		{Text: "Fast · Thinking off", Title: "Claude options", Menu: sdui.ChipMenuOptions, Help: "Claude options", NonDefault: true},
		{Text: "Merge to main", Title: finishTitle, Menu: sdui.ChipMenuFinish, Help: finishHelp},
	}, nodesOf(tree, "composer")[0].Props["chip"])
}

func TestCodexChildChipShowsTheOtherOptionsAsDotsAndNoFinish(t *testing.T) {
	t.Parallel()
	var configs []acp.SessionConfigOption
	require.NoError(t, json.Unmarshal([]byte(`[
		{"id":"model","name":"Model","category":"model","type":"select","currentValue":"astra","options":[{"value":"astra","name":"6 Astra"}]},
		{"id":"reasoning","name":"Effort","category":"thought_level","type":"select","currentValue":"high","options":[{"value":"high","name":"High"}]},
		{"id":"collaboration","name":"Collaboration mode","type":"select","currentValue":"default","options":[{"value":"default","name":"Default"},{"value":"plan","name":"Plan"}]}
	]`), &configs))
	v := transcriptView{Session: record{ID: "agt_2", ParentSession: "agt_1", Worktree: "/r/a", Agent: "codex", Status: statusIdle, Mode: "auto"}, Modes: []acp.SessionMode{{ID: "auto", Name: "Auto review"}}, Configs: configs}
	parts := composerChip(screen{View: v})
	assert.Equal(t, []string{"Codex", "Auto review", "6 Astra · High", moreWord}, []string{parts[0].Text, parts[1].Text, parts[2].Text, parts[3].Text})
	assert.Len(t, parts, 4)
	assert.False(t, parts[3].NonDefault)
}

func TestIdleOptionsMoveIntoTheFinishListUntilOneIsOn(t *testing.T) {
	t.Parallel()
	var configs []acp.SessionConfigOption
	require.NoError(t, json.Unmarshal([]byte(`[
		{"id":"model","name":"Model","category":"model","type":"select","currentValue":"opus","options":[{"value":"opus","name":"Opus 5.5"}]},
		{"id":"fast","name":"Fast mode","category":"model_config","type":"boolean","currentValue":false}
	]`), &configs))
	sc := screen{View: transcriptView{Session: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusIdle, Finish: finishMerge}, Configs: configs}, Defaults: sessionDefaults{Configs: map[string]string{}}}
	var menus []string
	for _, p := range composerChip(sc) {
		menus = append(menus, p.Menu)
	}
	assert.Equal(t, []string{"", sdui.ChipMenuModel, sdui.ChipMenuFinish}, menus)
	all := pickers(sc)
	assert.Equal(t, sdui.Picker{ID: "fast", Title: "Fast mode", Help: "Fast mode", Value: "false", Options: toggleOptions, Toggle: true, Section: sdui.ChipMenuFinish}, all[len(all)-1])

	sc.View.Configs[1].CurrentValue = json.RawMessage("true")
	assert.Equal(t, sdui.ChipMenuOptions, composerChip(sc)[2].Menu)
	assert.Equal(t, sdui.ChipMenuOptions, pickers(sc)[1].Section)
}

func TestDefaultCacheRetriesAReadErrorAndKeepsNotFound(t *testing.T) {
	t.Parallel()
	var c defaultCache
	reads := 0
	failing := func() (string, error) { reads++; return "", errors.New("storage down") }
	assert.Empty(t, c.get("mode/a", failing))
	assert.Equal(t, "plan", c.get("mode/a", func() (string, error) { reads++; return "plan", nil }))
	assert.Equal(t, "plan", c.get("mode/a", failing))
	assert.Empty(t, c.get("mode/b", func() (string, error) { reads++; return "", nil }))
	assert.Empty(t, c.get("mode/b", failing))
	assert.Equal(t, 3, reads)
}

func TestComposerShowsAContextChipOnceWhenTheViewAndTheCodePanelBothHaveIt(t *testing.T) {
	t.Parallel()
	chip := contextChip{chip: sdui.Attachment{ID: ctxChipPrefix + "file", Kind: "file", Path: "a.go", Context: true}}
	v := transcriptView{Session: record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, Status: statusIdle}}
	tree := mainView(screen{View: v, Composer: "agt_1/composer/0", Chips: []contextChip{chip}, Code: &codePanel{Chips: []contextChip{chip}}})

	require.NoError(t, internalsdui.Validate(tree))
	assert.Len(t, nodesOf(tree, "composer")[0].Props["attachments"], 1)
}

func TestComposerClipsCommandDescriptions(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", commandRunes+50)
	v := transcriptView{
		Session:  record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, Status: statusIdle},
		Commands: []acp.AvailableCommand{{Name: "short", Description: "Review the diff"}, {Name: "long", Description: long}},
	}
	tree := mainView(screen{View: v, Composer: "agt_1/composer/0"})
	require.NoError(t, internalsdui.Validate(tree))

	got := nodesOf(tree, "composer")[0].Props["commands"].([]sdui.Command)
	assert.Equal(t, "Review the diff", got[0].Description)
	assert.Equal(t, strings.Repeat("é", commandRunes)+"…", got[1].Description)
}

func TestPromptBlocksImage(t *testing.T) {
	t.Parallel()
	args := promptArgs{Text: "look", Attachments: []attachment{{Kind: "image", MimeType: "image/jpeg", Data: "AAAA"}}}
	assert.Equal(t, []acp.ContentBlock{{Type: "text", Text: "look"}, {Type: "image", Data: "AAAA", MimeType: "image/jpeg"}}, promptBlocks(args, "/r", acp.PromptCapabilities{Image: true}))
	assert.Equal(t, []acp.ContentBlock{{Type: "text", Text: "look"}, {Type: "text", Text: imageOmitted}}, promptBlocks(args, "/r", acp.PromptCapabilities{}))
	args.Text = ""
	assert.Equal(t, []acp.ContentBlock{{Type: "image", Data: "AAAA", MimeType: "image/jpeg"}}, sendable(promptBlocks(args, "/r", acp.PromptCapabilities{Image: true})))
}

func TestDropImageData(t *testing.T) {
	t.Parallel()
	entries := []*entry{{Kind: entryUser, Content: []json.RawMessage{rawJSON(t, acp.ContentBlock{Type: "text", Text: "see"}), rawJSON(t, acp.ContentBlock{Type: "image", Data: "AAAA", MimeType: "image/jpeg"})}}}
	dropImageData(entries)
	assert.JSONEq(t, `{"type":"image","mimeType":"image/jpeg"}`, string(entries[0].Content[1]))
}

func TestChildStatusesAggregateActiveDescendants(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "agt_p", Status: statusDone},
		{ID: "agt_c", Status: statusIdle, lineage: lineage{ParentSession: "agt_p"}},
		{ID: "agt_g", Status: statusRunning, lineage: lineage{ParentSession: "agt_c"}},
		{ID: "agt_w", Status: statusWaiting, lineage: lineage{ParentSession: "agt_p"}},
		{ID: "agt_q", Status: statusDone, Asks: true},
		{ID: "agt_r", Status: statusRunning, lineage: lineage{ParentSession: "agt_q"}},
		{ID: "agt_x", Status: statusError},
		{ID: "agt_y", Status: statusRunning, lineage: lineage{ParentSession: "agt_x"}},
		{ID: "agt_o", Status: statusDone},
		{ID: "agt_l", Status: statusDone, lineage: lineage{ParentSession: "agt_o"}},
		{ID: "agt_rv", Status: statusRunning, GateFor: &gateFor{Lander: "agt_l", Old: "a", Tree: "b"}},
		{ID: "agt_v", Status: statusDone},
		{ID: "agt_rd", Status: statusRunning, GateFor: &gateFor{Lander: "agt_v", Old: "a", Tree: "b", Done: true}},
	}

	assert.Equal(t, map[string]string{"agt_p": statusWaiting, "agt_c": statusRunning, "agt_o": statusRunning, "agt_l": statusRunning}, childStatuses(recs, nil))
}

func TestCloseBusyAsksWhileATurnRuns(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "agt_run", Status: statusRunning},
		{ID: "agt_wait", Status: statusWaiting},
		{ID: "agt_p", Status: statusDone},
		{ID: "agt_c", Status: statusIdle, lineage: lineage{ParentSession: "agt_p"}},
		{ID: "agt_g", Status: statusRunning, lineage: lineage{ParentSession: "agt_c"}},
		{ID: "agt_both", Status: statusRunning},
		{ID: "agt_ask", Status: statusDone, lineage: lineage{ParentSession: "agt_both"}, AsksParent: true},
		{ID: "agt_idle", Status: statusDone},
		{ID: "agt_gone", Status: statusClosed, lineage: lineage{ParentSession: "agt_idle"}},
		{ID: "agt_closed", Status: statusClosed},
		{ID: "agt_late", Status: statusRunning, lineage: lineage{ParentSession: "agt_closed"}},
	}
	for id, want := range map[string]string{
		"agt_run":    busySelf,
		"agt_wait":   busySelf,
		"agt_p":      busyChild,
		"agt_both":   busyBoth,
		"agt_idle":   "",
		"agt_closed": busyChild,
	} {
		rec := recs[slices.IndexFunc(recs, func(r record) bool { return r.ID == id })]
		assert.Equal(t, busyResult{Busy: want != "", Message: want}, closeBusy(rec, kidsOf(recs)), id)
	}
}

func TestSidebarShowsParentWaitingForChildren(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tc := range []struct {
		children, icon, tone, detail string
		afk                          bool
	}{
		{statusRunning, "play.circle", "accent", "AFK · Waiting for child sessions", true},
		{statusWaiting, "exclamationmark.circle", "warning", "Child session waiting", false},
	} {
		rows := []sessionRow{{Rec: record{ID: "agt_p", Worktree: "/r/a", Agent: agentClaude, Status: statusDone, UpdatedAt: now, AFK: tc.afk}, Children: tc.children}}
		tree := sidebarView(rows, "", nil, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
		require.NoError(t, internalsdui.Validate(tree))

		items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
		require.Len(t, items, 1, tc.children)
		item := items[0]
		assert.Equal(t, []string{tc.icon, tc.tone, ""}, []string{item.Icon, item.Tone, item.Detail}, tc.children)
		assert.Contains(t, item.Help, tc.detail, tc.children)
	}
}

func TestHeaderMetaRepeatsTheSidebarDetail(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tc := range []struct {
		name     string
		rec      record
		row      sessionRow
		children string
		meta     any
	}{
		{"children", record{Status: statusDone, AFK: true}, sessionRow{}, statusRunning, "AFK · Waiting for child sessions"},
		{"running", record{Status: statusRunning}, sessionRow{Notify: notifyMuted, Started: now.Add(-15 * time.Minute), Activity: "go test ./..."}, "", "Muted · 15 min · go test ./..."},
		{"badged", record{Status: statusWaiting}, sessionRow{}, "", nil},
	} {
		tc.rec.ID, tc.rec.Worktree, tc.rec.Agent = "agt_p", "/r/a", agentClaude
		tree := mainView(screen{View: transcriptView{Session: tc.rec}, Row: tc.row, Now: now, Children: tc.children, Composer: "agt_p/composer/0"})
		require.NoError(t, internalsdui.Validate(tree), tc.name)

		assert.Equal(t, tc.meta, nodesOf(tree, "header")[0].Props["meta"], tc.name)
	}
}

func TestSessionHeaderSendsDetailsContextAndUrgentBadgesFirst(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 28, 17, 0, 0, 0, time.Local)
	rec := record{ID: "agt_p", Worktree: "/r/a", Agent: agentClaude, Status: statusError, AFK: true, CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-time.Minute)}
	sc := screen{
		View:       transcriptView{Session: rec, Usage: &acp.UsageUpdate{Used: 170_000, Size: 200_000}},
		Row:        sessionRow{Notify: notifyMuted, Ungated: &ungatedView{Badge: "ungated"}},
		Branch:     "main",
		QueueLine:  "1/2 → main · testing",
		Share:      map[string]float64{windowFiveHour: 6, windowSevenDay: 0.2},
		WeekResets: time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local).Unix(),
		Now:        now,
		Composer:   "agt_p/composer/0",
	}
	tree := mainView(sc)
	require.NoError(t, internalsdui.Validate(tree))

	h := nodesOf(tree, "header")[0]
	assert.Equal(t, []sdui.HeaderDetail{
		{Label: "Activity", Value: "1 min ago · since 16:58"},
		{Label: "Branch", Value: "main · no worktree"},
		{Label: "Landing", Value: "1/2 → main · testing"},
		{Label: "Context", Value: "85% · 170k / 200k"},
		{Label: "Handoff", Value: "off"},
		{Label: "Limits", Value: "5 h ≈6% · 7 d <1% · resets Mon"},
	}, h.Props["details"])
	assert.Equal(t, sdui.HeaderContext{Fill: 85, Tone: "warning"}, h.Props["context"])
	assert.Equal(t, true, h.Props["compact"])
	assert.Contains(t, h.Props["meta"], "85% context")
	badges := h.Props["badges"].([]sdui.HeaderBadge)
	assert.Equal(t, []string{"danger", "neutral"}, []string{badges[0].Tone, badges[1].Tone})
	assert.Len(t, badges, 2)
}

func TestPendingPermissionDocksAboveTheComposer(t *testing.T) {
	t.Parallel()
	call := rawJSON(t, map[string]string{"title": "go test", "kind": "execute"})
	options := []acp.PermissionOption{{OptionID: "always", Name: "Always Allow", Kind: "allow_always"}, {OptionID: "allow", Name: "Allow", Kind: "allow_once"}, {OptionID: "deny", Name: "Reject", Kind: "reject_once"}}
	v := transcriptView{
		Session: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusWaiting, Mode: "default"},
		Modes:   []acp.SessionMode{{ID: "default", Name: "Default"}},
		Entries: []*entry{
			{Kind: entryPermission, ID: "perm-1", Turn: 1, ToolCall: call, Outcome: &acp.PermissionOutcome{Outcome: acp.OutcomeSelected, OptionID: "allow"}},
			{Kind: entryPermission, ID: "perm-stale", Turn: 1, ToolCall: call},
			{Kind: entryPermission, ID: "perm-2", Turn: 2, ToolCall: call, Options: options},
			{Kind: entryPermission, ID: "perm-3", Turn: 2, ToolCall: call, Options: options},
		},
	}
	tree := mainView(screen{View: v, Composer: "agt_1/composer/0", Pending: map[string]bool{"perm-2": true, "perm-3": true}})
	require.NoError(t, internalsdui.Validate(tree))

	inTranscript := nodesOf(nodesOf(tree, "transcript")[0], "permissionCard")
	assert.Len(t, inTranscript, 2)
	docked := tree.Children[len(tree.Children)-2]
	require.Equal(t, "permissionCard", docked.Type)
	assert.Equal(t, "perm-2", docked.Props["request"])
	assert.Len(t, nodesOf(tree, "permissionCard"), 3)
	got := docked.Props["options"].([]sdui.PermissionOption)
	assert.Equal(t, []string{"allow", "always", "deny"}, []string{got[0].ID, got[1].ID, got[2].ID})
	assert.Equal(t, "Ask before edits", nodesOf(tree, "composer")[0].Props["modes"].([]sdui.Option)[0].Label)
}

func TestToolCardFollowsToolUpdates(t *testing.T) {
	t.Parallel()
	s := newSession(record{}, nil, true, nil)
	s.running = true
	status := func() any {
		v := s.view(0)
		require.Len(t, v.Entries, 1)
		return entryNode(screen{View: v}, v.Entries[0], "").node.Props["status"]
	}
	s.applyTool(true, 1, rawJSON(t, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Read", "kind": "read", "status": "in_progress"}))
	assert.Equal(t, "in_progress", status())

	s.applyTool(false, 1, rawJSON(t, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed"}))
	assert.Equal(t, "completed", status())

	s.applyTool(false, 1, rawJSON(t, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "in_progress"}))
	s.running = false
	assert.Equal(t, "cancelled", status())
}

func TestCodePanelHeaderAndStarters(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusIdle}
	idle := screen{View: transcriptView{Session: rec}, Composer: "agt_1/composer/0", Branch: "docs/design-brief"}
	tree := codeView([]record{rec}, idle, codePanel{Back: backButton(), Worktree: "side", File: "/r/a/internal/notify/notify.go"})
	require.NoError(t, internalsdui.Validate(tree))

	assert.Subset(t, texts(tree), []string{"New chat in docs/design-brief", starterNote})
	row := tree.Children[0].Children[0].Children
	assert.Equal(t, []string{"icon", "text", "spacer"}, []string{row[0].Type, row[1].Type, row[2].Type})
	assert.Equal(t, []any{"circle", newSessionLabel}, []any{row[0].Props["name"], row[1].Props["text"]})
	assert.NotContains(t, texts(tree), "side")
	assert.Empty(t, nodesOf(tree, "select"))
	assert.Equal(t, "notify.go", nodesOf(tree, "badge")[0].Props["text"])
	var starts []string
	for _, b := range nodesOf(tree, "button") {
		if b.Props["action"] == actStarter {
			assert.NotContains(t, b.Props, "shortcut")
			starts = append(starts, b.Props["label"].(string))
		}
	}
	assert.Equal(t, []string{"Explain notify.go", "Review the last commit", "Write a test for notify.go"}, starts)
}

func TestCodePanelOnUnstartedGraphStep(t *testing.T) {
	t.Parallel()
	coderRun := &agentsapi.Run{ID: "gr_1", Title: "Review loop", After: []agentsapi.RunAfter{{Role: "Reviewer", On: "outcome", Outcome: "changes"}}}
	reviewerRun := &agentsapi.Run{ID: "gr_1", Title: "Review loop", After: []agentsapi.RunAfter{{Role: "Coder", On: "done"}, {Role: "Coder", On: "error"}}}
	coder := record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Title: "Review loop · Coder", Status: statusWaiting, Run: coderRun, CreatedAt: time.Unix(1, 0)}
	reviewer := record{ID: "agt_2", Worktree: "/r/a", Agent: agentClaude, Title: "Review loop · Reviewer", Status: statusIdle, Run: reviewerRun, CreatedAt: time.Unix(2, 0)}
	sc := screen{View: transcriptView{Session: reviewer}, Composer: "agt_2/composer/0"}
	tree := codeView([]record{coder, reviewer}, sc, codePanel{Back: sdui.WithAction(sdui.Button(chatBackNode, backLabel, "chevron.left"), actChatBack)})
	require.NoError(t, internalsdui.Validate(tree))

	composer := nodesOf(tree, "composer")
	require.Len(t, composer, 1)
	assert.Equal(t, []any{true, "Reviewer runs as part of Review loop"}, []any{composer[0].Props["disabled"], composer[0].Props["placeholder"]})
	assert.Equal(t, graphIcon, tree.Children[0].Children[0].Children[0].Props["name"])
	assert.Equal(t, true, nodesOf(tree, "transcript")[0].Props["center"])
	assert.Contains(t, texts(tree), "It starts on its own when Coder finishes its turn or stops with an error, and gets Coder's result. You can write here once it has run.")
	tones := map[string]any{}
	for _, n := range append(nodesOf(tree, "text"), nodesOf(tree, "icon")...) {
		tones[cmp.Or(n.Props["text"], n.Props["name"]).(string)] = n.Props["tone"]
	}
	assert.Contains(t, tones, "Reviewer is a step of Review loop")
	assert.Equal(t, "warning", tones["waiting for you"])
	assert.Equal(t, "warning", tones[statusIcons[statusWaiting]])
	assert.Contains(t, tones, "not started · runs after Coder")
	assert.Empty(t, nodesOf(tree, "badge"))
	var actions []string
	for _, b := range nodesOf(tree, "button") {
		if action, ok := b.Props["action"].(string); ok {
			actions = append(actions, action)
		}
	}
	assert.Subset(t, actions, []string{actOpenGraphs, actChatNew})
}

func TestStepNoteNamesEveryIncomingEdge(t *testing.T) {
	t.Parallel()
	after := []agentsapi.RunAfter{{Role: "Reviewer", On: "outcome", Outcome: "changes"}, {Role: "Tester", On: "asks"}}
	assert.Equal(t, "It starts on its own when Reviewer says changes or Tester asks a question, and gets their result. You can write here once it has run.", stepNoteFor(after))
}

func TestEntryNodeCachedUntilEntryChanges(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "agt_1"}, nil, true, nil)
	chunk := func(text string) {
		s.applyUpdate(1, rawJSON(t, map[string]any{"sessionUpdate": acp.UpdateAgentMessageChunk, "content": map[string]string{"type": "text", "text": text}}))
	}
	message := func() sdui.Node {
		v := s.view(0)
		require.Len(t, v.Entries, 1)
		return entryNode(screen{View: v}, v.Entries[0], "").node
	}
	chunk("Hello")
	first := message()
	assert.Equal(t, reflect.ValueOf(first.Props).Pointer(), reflect.ValueOf(message().Props).Pointer())

	chunk(", world")
	assert.Equal(t, "Hello, world", message().Props["text"])
}

func TestFailedSessionReadsInWords(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err, detail, badge, line string
	}{
		{"acp error -32603: exit status 1", "exit 1", "Stopped · exit 1", "Claude exited with status 1."},
		{"acp error -32603: Internal error: socket hang up", "Stopped", "Stopped · error", "Claude stopped: socket hang up"},
		{"Claude is temporarily overloaded.\nmore", "Stopped", "Stopped · error", "Claude is temporarily overloaded."},
		{"", "Stopped", "Stopped · error", "Claude stopped with an error."},
	}
	for _, tc := range cases {
		rec := record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusError, Error: tc.err}
		tree := sidebarView([]sessionRow{{Rec: rec}}, "", nil, time.Now(), "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
		require.NoError(t, internalsdui.Validate(tree))
		item := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)[0]
		assert.Equal(t, []string{"xmark.circle", "danger", strings.TrimSuffix("failed · "+tc.detail, " · Stopped")}, []string{item.Icon, item.Tone, item.Detail}, tc.err)

		main := mainView(screen{View: transcriptView{Session: rec}, Composer: "agt_1/composer/0"})
		require.NoError(t, internalsdui.Validate(main))
		assert.Equal(t, []sdui.HeaderBadge{{Text: tc.badge, Tone: "danger"}}, nodesOf(main, "header")[0].Props["badges"], tc.err)
		assert.Contains(t, texts(main), tc.line, tc.err)
		assert.Equal(t, sessionFailure{Word: tc.detail, Badge: tc.badge, Line: tc.line}, failureOf(rec), tc.err)
	}
}

func TestFailedSessionOffersTheMacButtonsAsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		needsAuth, cannotResume bool
		id, label, command      string
	}{
		{false, false, "retry", "Retry", "agents.resume"},
		{true, false, "signin", "Sign in", ""},
		{false, true, "continue", "Hand off to a new session", "agents.handoff"},
	}
	for _, tc := range cases {
		rec := record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusError, Error: "exit status 1"}
		main := mainView(screen{View: transcriptView{Session: rec}, Composer: "agt_1/composer/0", NeedsAuth: tc.needsAuth, Continue: tc.cannotResume})
		require.NoError(t, internalsdui.Validate(main))
		require.True(t, slices.ContainsFunc(nodesOf(main, "button"), func(b sdui.Node) bool { return b.ID == "agt_1/"+tc.id }), tc.id)

		acts := failureActions(rec.ID, tc.needsAuth, tc.cannotResume, false)
		require.Len(t, acts, 1, tc.id)
		assert.Equal(t, []string{tc.id, tc.label, tc.command}, []string{acts[0].ID, acts[0].Label, acts[0].Command}, tc.id)
		if tc.command != "" {
			assert.Equal(t, map[string]string{"session": "agt_1"}, acts[0].Args, tc.id)
		}
	}
}

func TestSidebarNeverFoldsSessionThatNeedsYou(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{
		{Rec: record{ID: "agt_p", Worktree: "/r/a", Agent: agentClaude, Status: statusRunning}},
		{Rec: record{ID: "agt_c", Worktree: "/r/a", Agent: agentClaude, Status: statusWaiting, lineage: lineage{ParentSession: "agt_p"}}, Since: now},
	}
	tree := sidebarView(rows, "", map[string]bool{"/r/a": true, expandPrefix + "agt_p": true}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))

	parent := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)[0]
	assert.True(t, parent.Expanded)
	require.Len(t, parent.Children, 1)
	assert.Equal(t, "agt_c", parent.Children[0].ID)
}

func TestSidebarLeavesServiceSessionsToTheDock(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{
		{Rec: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusRunning}},
		{Rec: record{ID: "agt_2", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, UpdatedAt: now}},
		{Rec: record{ID: "agt_v", Worktree: "/r/a", Agent: agentClaude, Title: "Voice", Status: statusRunning, SystemPrompt: "route"}},
	}
	groups := func(rows []sessionRow) []sdui.TreeItem {
		tree := sidebarView(rows, "", map[string]bool{"/r/a": true}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
		require.NoError(t, internalsdui.Validate(tree))
		return nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	}
	rows[2].Rec.Status, rows[2].Since = statusWaiting, now
	assert.Equal(t, []string{"agt_1", groupPrefix + closedKey}, ids(groups(rows)))
}

func TestChildAskingParentShowsAsAskingParent(t *testing.T) {
	t.Parallel()
	parent := record{ID: "agt_p", Status: statusDone}
	kid := record{ID: "agt_c", Status: statusWaiting, AsksParent: true, lineage: lineage{ParentSession: "agt_p"}}

	item := sessionItem(sessionRow{Rec: kid}, 0, time.Now())
	assert.Equal(t, "arrow.up.circle", item.Icon)
	assert.Empty(t, item.Detail)
	assert.Contains(t, item.Help, "asking parent")
	assert.False(t, needsYou(kid))
	assert.Equal(t, statusRunning, childStatuses([]record{parent, kid}, nil)["agt_p"])
}

func TestThoughtCarriesItsDuration(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	v := transcriptView{
		Session: record{ID: "agt_1", Agent: agentClaude, Status: statusRunning},
		Entries: []*entry{
			{Kind: entryThought, ID: "t1", Turn: 1, Text: "weighing", At: at},
			{Kind: entryAgent, ID: "a1", Turn: 1, Text: "done", At: at.Add(4200 * time.Millisecond)},
			{Kind: entryThought, ID: "t2", Turn: 1, Text: "still thinking", At: at.Add(5 * time.Second)},
		},
	}
	tree := transcript(screen{View: v})
	require.NoError(t, internalsdui.Validate(tree))

	var seconds []any
	for _, n := range nodesOf(tree, "message") {
		if n.Props["role"] == "thought" {
			seconds = append(seconds, n.Props["seconds"])
		}
	}
	assert.Equal(t, []any{4, nil}, seconds)
}

func TestSessionHeaderHasNoCaption(t *testing.T) {
	t.Parallel()
	v := transcriptView{
		Session: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Title: "Rate-limit", Status: statusWaiting, Mode: "default"},
		Modes:   []acp.SessionMode{{ID: "default", Name: "Default"}},
	}
	tree := mainView(screen{View: v, Branch: branchLabel("(detached 03a9ff5f)"), Composer: "agt_1/composer/0"})
	require.NoError(t, internalsdui.Validate(tree))

	h := nodesOf(tree, "header")[0]
	assert.Equal(t, []any{"Rate-limit", "waiting"}, []any{h.Props["title"], h.Props["status"]})
	assert.NotContains(t, h.Props, "agent")
	assert.NotContains(t, h.Props, "branch")
	assert.NotContains(t, h.Props, "mode")
	assert.Equal(t, []sdui.HeaderBadge{{Text: "waiting for you", Tone: "warning"}}, h.Props["badges"])
	assert.Equal(t, []string{"agt_1/stop"}, []string{h.Children[0].ID})
}

func TestPermissionCardForACommand(t *testing.T) {
	t.Parallel()
	call := rawJSON(t, map[string]any{"title": "go test ./internal/notify/...", "kind": "execute", "rawInput": map[string]string{"command": "go test ./internal/notify/...", "description": "Run the notify tests"}})
	options := []acp.PermissionOption{
		{OptionID: "reject", Name: "No", Kind: "reject_once"},
		{OptionID: "allow-with-updates", Name: "Yes, and don't ask again for go test and go vet commands", Kind: "allow_always"},
		{OptionID: "allow-once", Name: "Yes", Kind: "allow_once"},
		{OptionID: "never", Name: "No, never", Kind: "reject_always"},
	}
	v := transcriptView{Session: record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Status: statusWaiting}, Entries: []*entry{{Kind: entryPermission, ID: "perm-1", Turn: 1, ToolCall: call, Options: options}}}
	card := permissionCard(screen{View: v, Workspace: "shop", Pending: map[string]bool{"perm-1": true}}, v.Entries[0])
	require.NoError(t, internalsdui.Validate(card))

	assert.Equal(t, []any{"Run a command?", "go test ./internal/notify/...", "Claude says: Run the notify tests"}, []any{card.Props["title"], card.Props["command"], card.Props["caption"]})
	assert.Equal(t, []sdui.PermissionOption{
		{ID: "allow-once", Label: "Allow once", Kind: "allow_once", Shortcut: "opt+1"},
		{ID: "allow-with-updates", Label: "Always allow…", Kind: "allow_always", Shortcut: "opt+2", Rule: "Bash(go test:*) Bash(go vet:*)", Scope: "in shop on this Mac", Workspace: "shop"},
		{ID: "reject", Label: "Reject", Kind: "reject_once", Shortcut: "opt+3"},
		{ID: "never", Label: "Always reject", Kind: "reject_always", Menu: true},
	}, card.Props["options"])
}

func TestComposerPlaceholderFollowsState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		rec     record
		pending map[string]bool
		sent    bool
		want    string
	}{
		{record{Status: statusIdle}, nil, false, "Message Claude… · / commands, @ files"},
		{record{Status: statusIdle}, nil, true, "Message Claude…"},
		{record{Status: statusRunning}, nil, true, "Queue a message"},
		{record{Status: statusDone, Asks: true}, nil, true, "Answer Claude…"},
		{record{Status: statusWaiting}, map[string]bool{"elicitation-1": true}, true, "Answer Claude…"},
	} {
		tc.rec.ID, tc.rec.Agent = "agt_1", agentClaude
		entries := []*entry{{Kind: entryElicitation, ID: "elicitation-1", Turn: 1}}
		if tc.sent {
			entries = append(entries, &entry{Kind: entryUser, ID: "prompt-1", Turn: 1, Text: "hi"})
		}
		n := composer(screen{View: transcriptView{Session: tc.rec, Entries: entries}, Composer: "agt_1/composer/0", Pending: tc.pending})
		assert.Equal(t, tc.want, n.Props["placeholder"], tc.rec.Status)
		assert.Nil(t, n.Props["hint"])
	}
}

func TestShownPromptDropsIDs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, `[Clubmate] Child "Fix tests" is done.`, shownPrompt(`[Clubmate] Child "Fix tests" (agt_a928b82b8bcb94ab) is done.`))
	head := fmt.Sprintf(handoffHead, "Old", "agt_0123abcd", "/r/a", "agt_0123abcd")
	assert.Equal(t, `[Clubmate handoff] You continue agent session "Old" in /r/a; it is closed now.`, shownPrompt(head))
	stored := `[Clubmate handoff] You continue agent session "Old" (agt_0123abcd) in /r/a; it is closed now. Read its full transcript with agents.transcript session=agt_0123abcd when this summary is not enough.`
	assert.Equal(t, `[Clubmate handoff] You continue agent session "Old" in /r/a; it is closed now.`, shownPrompt(stored))
}

func TestReviewStatusYieldsToAsks(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_1", Status: statusDone, Review: true}

	assert.Equal(t, statusReview, displayStatus(rec, ""))
	assert.Equal(t, "review", activity(sessionRow{Rec: rec}, time.Now()))
	rec.Asks = true
	assert.Equal(t, statusAsks, displayStatus(rec, ""))
}

func TestViewShortcutsDeclared(t *testing.T) {
	t.Parallel()
	options := make([]elicitOption, maxOptionShortcut+1)
	for i := range options {
		options[i] = elicitOption{Value: strconv.Itoa(i), Label: strconv.Itoa(i)}
	}
	toggle, ok := contextButton(screen{View: transcriptView{Session: record{ID: "agt_1", Agent: agentClaude, AgentSessionID: "s"}}})
	require.True(t, ok)
	en := &entry{Options: []acp.PermissionOption{{OptionID: "once", Kind: "allow_once"}, {OptionID: "always", Kind: "allow_always"}, {OptionID: "reject", Kind: "reject_once"}, {OptionID: "never", Kind: "reject_always"}}}
	card := sdui.PermissionCard("p", "permission-1", sdui.PermissionCardProps{Text: "Run?", Options: permissionOptions("ws", en, toolFields{})})
	fields := []elicitField{{Key: "q", Type: fieldChoice, Options: options}}
	shortcuttest.RequireDeclared(t, append(fieldNodes("q", fields, labelsEnglish, nil, optionAsides{}, ""), toggle, card)...)
}

func TestNeedsAnswer(t *testing.T) {
	t.Parallel()
	choice := elicitField{Key: "question_0", Type: fieldChoice}
	multi := elicitField{Key: "question_1", Type: fieldMulti}
	other := elicitField{Key: "question_0_custom", Type: fieldText}
	cases := []struct {
		name   string
		fields []elicitField
		want   bool
	}{
		{"questions with Other", []elicitField{choice, other, multi}, true},
		{"no fields", nil, false},
		{"a free text field", []elicitField{choice, {Key: "note", Type: fieldText}}, false},
		{"a number", []elicitField{{Key: "n", Type: fieldNumber}}, false},
		{"a boolean", []elicitField{multi, {Key: "b", Type: fieldBoolean}}, false},
		{"its own required", []elicitField{{Key: "question_0", Type: fieldChoice, Required: true}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, needsAnswer(tc.fields))
		})
	}
}

func TestHeaderValidatesForEveryDisplayStatus(t *testing.T) {
	t.Parallel()
	cases := []struct {
		rec      record
		children string
	}{
		{rec: record{Status: statusRunning}},
		{rec: record{Status: statusWaiting}},
		{rec: record{Status: statusDone, Asks: true}},
		{rec: record{Status: statusWaiting, AsksParent: true, lineage: lineage{ParentSession: "agt_p"}}},
		{rec: record{Status: statusDone, Review: true}},
		{rec: record{Status: statusDone}},
		{rec: record{Status: statusIdle}},
		{rec: record{Status: statusError}},
		{rec: record{Status: statusClosed}},
		{rec: record{Status: statusDone}, children: statusRunning},
		{rec: record{Status: statusDone}, children: statusWaiting},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		c.rec.ID = "agt_1"
		display := displayStatus(c.rec, c.children)
		seen[display] = true
		tree := header(screen{View: transcriptView{Session: c.rec}, Children: c.children, Now: time.Now()})
		require.NoError(t, internalsdui.Validate(tree), display)
	}
	assert.Len(t, seen, len(statusIcons))
}

func TestSidebarPausedGroupsPerResetAboveTheWorktrees(t *testing.T) {
	t.Parallel()
	now := time.Now()
	soon := now.Add(2 * time.Hour).Truncate(time.Minute)
	later := now.Add(72 * time.Hour).Truncate(time.Minute)
	paused := func(id, wt string, at time.Time) sessionRow {
		return sessionRow{Rec: record{ID: id, Worktree: wt, Agent: agentClaude, Title: id, Status: statusError, LimitWait: &limitWait{At: at}}, Group: groupPaused, Until: at.Unix()}
	}
	rows := []sessionRow{
		{Rec: record{ID: "agt_run", Worktree: "/r/a", Agent: agentClaude, Title: "Run", Status: statusRunning}},
		paused("agt_later", "/r/a", later),
		paused("agt_a", "/r/a", soon),
		paused("agt_b", "/r/b", soon),
	}
	tree := sidebarView(rows, "", nil, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))

	items := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	require.Len(t, items, 3)
	assert.Equal(t, []string{"Paused until " + soon.Format("15:04"), "Paused until " + later.Format("Mon"), "Run"}, []string{items[0].Label, items[1].Label, items[2].Label})
	assert.Equal(t, []string{"2", "1"}, []string{items[0].Detail, items[1].Detail})
	require.Len(t, items[0].Children, 2)
	assert.Equal(t, []string{"agt_a", "agt_b"}, []string{items[0].Children[0].ID, items[0].Children[1].ID})
	assert.Equal(t, []string{pausedIcon, ""}, []string{items[0].Children[0].Icon, items[0].Children[0].Tone})
	assert.Empty(t, items[0].Children[0].Detail)
	assert.Contains(t, items[0].Children[0].Help, "resumes "+soon.Format("15:04"))
	assert.Equal(t, pausedKey, foldKey(items[1].ID))

	folded := nodesOf(sidebarView(rows, "", map[string]bool{pausedKey: true}, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil), "tree")[0].Props["items"].([]sdui.TreeItem)
	assert.Empty(t, folded[0].Children)
	assert.Empty(t, folded[1].Children)
}

func TestEntryShapeMatchesTheBuiltNode(t *testing.T) {
	t.Parallel()
	tool := map[string]json.RawMessage{"title": json.RawMessage(`"ls"`), "kind": json.RawMessage(`"execute"`), "status": json.RawMessage(`"failed"`)}
	entries := []*entry{
		{Kind: entryUser, ID: "u", Text: "hi"},
		{Kind: entryAgent, ID: "a", Text: "  "},
		{Kind: entryAgent, ID: "b", Text: "text"},
		{Kind: entryThought, ID: "th", Text: "hmm"},
		{Kind: entryPlan, ID: "pl", Plan: json.RawMessage(`{"entries":[{"content":"x","status":"pending"}]}`)},
		{Kind: entryPlan, ID: "bad", Plan: json.RawMessage(`[`)},
		{Kind: entryTool, ID: "t", Tool: tool},
		{Kind: entryTool, ID: "h", Tool: tool, Hidden: true},
		{Kind: entryPermission, ID: "p", Tool: tool},
		{Kind: entryElicitation, ID: "e"},
		{Kind: entryElicitation, ID: "e2", Elicitation: &elicitation{Message: "Pick"}},
		{Kind: entryCompaction, ID: "c", Compaction: &compaction{}},
		{Kind: entryNotice, ID: "n0", Notice: json.RawMessage(`{}`)},
		{Kind: entryNotice, ID: "n1", Notice: json.RawMessage(`{"title":"Note"}`)},
		{Kind: entryOpenItems, ID: "o"},
	}
	sc := screen{View: transcriptView{Session: record{ID: "agt_1", Worktree: "/r"}, Entries: entries}}
	for i, en := range entries {
		n, ok := buildEntryNode(sc, en, "")
		show, tool := entryShape(sc, entries, i)
		assert.Equal(t, ok, show, en.ID)
		assert.Equal(t, ok && n.Type == "toolCard" && n.Props["standalone"] != true, tool, en.ID)
	}
}

func TestElicitationLabelsFollowQuestionLanguage(t *testing.T) {
	t.Parallel()
	note := "Type your own answer, or add a note to the option you chose above (optional)."
	cases := []struct {
		name, message, title, option string
		want                         elicitLabels
	}{
		{"russian", "Ответь на вопросы.", "Сколько держать резерв?", "10 минут", labelsRussian},
		{"english", "Please answer the questions.", "How long to hold stock?", "10 minutes", labelsEnglish},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			params := rawJSON(t, map[string]any{"mode": "form", "message": tc.message, "requestedSchema": map[string]any{"type": "object", "properties": map[string]any{
				"question_0":        map[string]any{"type": "string", "title": "Hold", "description": tc.title, "oneOf": []map[string]any{{"const": tc.option, "title": tc.option}}},
				"question_0_custom": map[string]any{"type": "string", "title": "Other", "description": note},
			}}})
			el, err := parseElicitation(params)
			require.NoError(t, err)
			require.NotNil(t, el.Labels)
			assert.Equal(t, tc.want, *el.Labels)

			en := &entry{Kind: entryElicitation, ID: "elicitation-1", Elicitation: el, AskDocs: []sdui.DocCard{{Path: "/r/plan.md", Kind: "markdown", Title: "Plan"}}}
			v := transcriptView{Session: record{ID: "agt_1", Agent: agentClaude}, Entries: []*entry{en}}
			card := elicitationCard(screen{View: v, Pending: map[string]bool{en.ID: true}}, en)
			other := nodesOf(card, "choice")[0].Props["other"].(sdui.ChoiceOther)
			assert.Equal(t, []string{tc.want.Other, tc.want.Answer}, []string{other.Label, other.Placeholder})
			buttons := nodesOf(card, "button")
			assert.Equal(t, []any{tc.want.Open + " Plan", tc.want.Send, tc.want.Skip}, []any{buttons[0].Props["label"], buttons[1].Props["label"], buttons[2].Props["label"]})
		})
	}
}

func TestQueueRowSaysAPromptWaitsForTheToolCall(t *testing.T) {
	t.Parallel()
	sc := screen{View: transcriptView{Session: record{ID: "s", Status: statusRunning}}, Queue: []queuedPrompt{{ID: "a", Text: "two", AfterTool: true}, {ID: "b", Text: "three", AfterTool: true, Steering: true}, {ID: "c", Text: "mine"}}}

	assert.Equal(t, []string{queuedNote, afterToolNote + " · two", "three", "mine"}, texts(queueView(sc)))
}
