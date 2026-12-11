package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRepoChildOutsideTheWorkspaceIsRefused(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	first, outside := newRepo(t), newRepo(t)
	workspace := f.workspace(t, first)
	parent := f.doneSession(t, workspace)

	err := f.runFrom(t, workspace, parent, "agents.new", map[string]any{"kind": "feature", "size": "S", "repo": outside, "slug": "pause"}, nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "connect it first")
}

func TestAgentsDriveATaskAndNeverAnswerForTheUser(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	workspace, _, second := f.twoFolders(t)
	parent := f.doneSession(t, workspace)
	third := newRepo(t)
	var asked struct {
		Request string `json:"request"`
	}

	require.NoError(t, f.runAs(t, workspace, parent, "agents.connect-repo", map[string]any{"repos": []map[string]any{{"path": third, "reason": "scope", "landsBy": "pr", "source": "its CLAUDE.md"}}}, &asked))
	require.NoError(t, f.runAs(t, workspace, parent, "agents.task", map[string]any{"slug": "pause", "repos": []map[string]any{{"path": second, "order": 1, "landsBy": "branch", "source": "no rules"}}}, nil))
	var kid struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.runAs(t, workspace, parent, "agents.new", map[string]any{"repo": second, "slug": "pause", "prompt": "hi", "kind": "feature", "size": "S"}, &kid))
	f.waitBranchChildDone(t, workspace, kid.Session)
	require.NoError(t, f.runAs(t, workspace, kid.Session, "agents.task-report", map[string]any{"state": "ready"}, nil))

	for id, args := range map[string]map[string]any{
		"agents.connect-answer": {"request": asked.Request, "answers": []map[string]any{{"path": third, "action": "connect"}}},
		"agents.land-answer":    {"request": "lr_1", "action": "merge"},
		"agents.repo-leave":     {"session": parent, "repo": second},
		"agents.repo-fix":       {"session": parent, "repo": second},
		"agents.folder-remove":  {"path": second},
	} {
		assert.ErrorContains(t, f.runAs(t, workspace, parent, id, args, nil), "unknown command", id)
	}
}
