package repocache

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/internal/gitrepo"
)

func TestFoldersAnswersAMemberWithoutGitAndConfirmsAMissFresh(t *testing.T) {
	opens := 0
	trees := []gitrepo.Worktree{{Path: "/r", Real: "/r"}, {Path: "/r/.worktrees/a", Real: "/r/.worktrees/a"}}
	cache := Folders{Open: func(context.Context, string) (*gitrepo.Folder, error) {
		opens++
		return &gitrepo.Folder{Repo: "/r", Real: "/r", Trees: trees, Checkout: trees[0]}, nil
	}}

	assert.True(t, cache.Member(t.Context(), []string{"/r"}, "/r/.worktrees/a"))
	assert.True(t, cache.Member(t.Context(), []string{"/r"}, "/r/.worktrees/a"))
	assert.Equal(t, 1, opens)

	trees = append(trees, gitrepo.Worktree{Path: "/r/.worktrees/b", Real: "/r/.worktrees/b"})
	assert.True(t, cache.Member(t.Context(), []string{"/r"}, "/r/.worktrees/b"))
	assert.Equal(t, 2, opens)
	assert.False(t, cache.Member(t.Context(), []string{"/r"}, "/r/.worktrees/none"))
}
