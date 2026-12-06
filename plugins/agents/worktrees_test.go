package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWorktreeCommandsStayOutOfAgentsReach(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	session := f.doneSession(t, workspace)

	for _, command := range []string{"git.worktree-index", "git.worktree-state"} {
		assert.ErrorContains(t, f.runAs(t, workspace, session, command, map[string]any{}, nil), "unknown command", command)
	}
}
