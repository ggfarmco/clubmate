package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWorkspacesWithClonesResumeOnce(t *testing.T) {
	t.Parallel()
	cloning := connectRepo{URL: "u", State: repoCloning, Op: "op1", Folder: "/a"}
	recs := []record{
		{Workspace: "w", ConnectRequests: []connectRequest{{Repos: []connectRepo{cloning, {Path: "/p", State: repoPending}}}}},
		{Workspace: "w", ConnectRequests: []connectRequest{{Repos: []connectRepo{cloning}}}},
		{Workspace: "idle", ConnectRequests: []connectRequest{{Repos: []connectRepo{{Path: "/p", State: repoPending}}}}},
	}

	assert.Equal(t, []string{"w"}, workspacesCloning(recs))
}

func TestOpenTaskKeepsTheSessionFromClosing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		state string
		want  bool
	}{
		{landWaits, true},
		{landPROpen, true},
		{landFailed, true},
		{landMerged, false},
		{landOnBranch, false},
		{landLeft, false},
	}
	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			t.Parallel()
			task := taskRecord{Repos: []taskRepo{{State: tt.state}}}

			assert.Equal(t, tt.want, task.open())
		})
	}
}

func TestAWorktreeWhoseMergedOrLandedChangedIsNotTheOneSeen(t *testing.T) {
	t.Parallel()
	seen := folderWorktree{Path: "/w", Branch: "feat", Read: true, Tip: "abc", Merged: true, Landed: true}
	unmerged, unlanded := seen, seen
	unmerged.Merged, unlanded.Landed = false, false

	assert.False(t, unmerged.same(seen))
	assert.False(t, unlanded.same(seen))
}
