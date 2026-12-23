package main_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type placed struct {
	Worktree, Label, Agent, AgentLabel, Blocked string
}

func TestPlaceIsWhereCmdNStartsAndABackgroundSessionThereIsNotSelected(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	repo := newRepo(t)
	feat, fix := addWorktree(t, repo, "feat"), addWorktree(t, repo, "fix")
	workspace := f.workspace(t, repo)
	place := func(args map[string]any) placed {
		var out placed
		require.NoError(t, f.run(t, workspace, "agents.place", args, &out))
		return out
	}
	at := func(worktree, branch string) placed {
		return placed{Worktree: worktree, Label: branch, Agent: "claude", AgentLabel: "Claude"}
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": feat}, nil))

	assert.Equal(t, at(repo, "main"), place(nil))
	assert.Equal(t, at(feat, "feat"), place(map[string]any{"selected": true}))
	assert.Equal(t, at(fix, "fix"), place(map[string]any{"selected": true, "worktree": fix}))
	assert.Equal(t, at(feat, "feat"), place(map[string]any{"selected": true, "worktree": filepath.Join(repo, "gone")}))

	const id = "agt_00112233445566aa"
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"prompt": "why is it slow?", "worktree": fix, "background": true, "session": id}, nil))
	assert.Equal(t, fix, f.session(t, workspace, id).Worktree)
	testutil.Never(t, func() bool { return place(map[string]any{"selected": true}) != at(feat, "feat") }, 300*time.Millisecond)
}
