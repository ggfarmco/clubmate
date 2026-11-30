package main_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func withID(id string) func(sdui.Node) bool {
	var has func(sdui.Node) bool
	has = func(n sdui.Node) bool {
		if n.ID == id {
			return true
		}
		for _, c := range n.Children {
			if has(c) {
				return true
			}
		}
		return false
	}
	return has
}

func without(id string) func(sdui.Node) bool {
	has := withID(id)
	return func(n sdui.Node) bool { return !has(n) }
}

func (f *fixture) sessionsWhere(t *testing.T, workspace string, n int, ok func(record) bool) []record {
	t.Helper()
	var rows []record
	testutil.Eventually(t, func() bool {
		rows = nil
		if f.run(t, workspace, "agents.sessions", map[string]any{}, &rows) != nil || len(rows) != n {
			return false
		}
		for _, r := range rows {
			if !ok(r) {
				return false
			}
		}
		return true
	}, restartWait)
	return rows
}

func TestPickerStartsThePickedAgentInTheHighlightedWorktree(t *testing.T) {
	t.Parallel()
	f := startCodex(t, map[string]any{})
	repo := newRepo(t)
	feat := addWorktree(t, repo, "feat")
	workspace := f.workspace(t, repo)

	f.h.Event(t, workspace, "agents.sidebar", "newWith", "newWith", map[string]any{"open": true})
	f.h.WaitSlot(t, workspace, "agents.sidebar", withID("newIn/list"))
	f.h.Event(t, workspace, "agents.sidebar", "newWith/form", "newInKey", map[string]any{"key": "tab", "cursor": "in:" + feat})
	f.h.WaitSlot(t, workspace, "agents.sidebar", withID("newIn/agents"))
	f.h.Event(t, workspace, "agents.sidebar", "newIn/agents", "newInPick", "codex")
	f.h.WaitSlot(t, workspace, "agents.sidebar", withID("newIn/list"))
	f.h.Event(t, workspace, "agents.sidebar", "newIn/list", "newInSelect", "in:"+feat)

	f.sessionsWhere(t, workspace, 1, func(r record) bool { return r.Agent == "codex" && r.Worktree == feat })
	f.h.WaitSlot(t, workspace, "agents.sidebar", without("newIn/list"))
}

func TestPickerNewBranchStartsInItsNewWorktree(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)

	f.h.Event(t, workspace, "agents.sidebar", "newWith", "newWith", map[string]any{"open": true})
	f.h.WaitSlot(t, workspace, "agents.sidebar", withID("newIn/list"))
	f.h.Event(t, workspace, "agents.sidebar", "newWith/form", "newInKey", map[string]any{"key": "cmd+return", "text": " t1 "})

	f.sessionsWhere(t, workspace, 1, func(r record) bool { return r.Worktree == filepath.Join(repo, ".worktrees", "t1") })
}

func TestGroupPlusStartsThereAndOptionClickOpensThePickerOnIt(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	repo := newRepo(t)
	feat := addWorktree(t, repo, "feat")
	workspace := f.workspace(t, repo)
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": feat}, nil))
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		for _, tree := range cardsOf(n, "tree") {
			raw, _ := json.Marshal(tree.Props["items"])
			var items []sdui.TreeItem
			_ = json.Unmarshal(raw, &items)
			for _, item := range items {
				if item.ID == "wt:"+feat && item.Add != nil {
					return true
				}
			}
		}
		return false
	})

	f.h.Event(t, workspace, "agents.sidebar", "sessions", "newIn", "wt:"+feat)
	f.sessionsWhere(t, workspace, 2, func(r record) bool { return r.Worktree == feat })

	params := map[string]any{"workspaceId": workspace, "slot": "agents.sidebar", "nodeId": "sessions", "action": "newIn", "value": "wt:" + feat, "modifiers": []string{"opt"}}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.event", params, nil))
	list := f.h.WaitSlot(t, workspace, "agents.sidebar", withID("newIn/list"))
	assert.Equal(t, "in:"+feat, focusOf(list, "newIn/list"))
	f.sessionsWhere(t, workspace, 2, func(r record) bool { return r.Worktree == feat })
}

func focusOf(n sdui.Node, id string) string {
	for _, l := range cardsOf(n, "list") {
		if l.ID == id {
			focus, _ := l.Props["focus"].(string)
			return focus
		}
	}
	return ""
}
