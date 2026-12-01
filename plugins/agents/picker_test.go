package main_test

import (
	"path/filepath"
	"testing"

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
