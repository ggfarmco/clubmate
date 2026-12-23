package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type archiveStep struct {
	Action string `json:"action"`
	Why    string `json:"why"`
}

type archivePlanRepo struct {
	Name      string      `json:"name"`
	Worktree  archiveStep `json:"worktree"`
	Branch    archiveStep `json:"branch"`
	IfRemoved archiveStep `json:"ifRemoved"`
	Anyway    bool        `json:"anyway"`
	Lost      string      `json:"lost"`
	Seen      string      `json:"seen"`
	Summary   string      `json:"summary"`
	State     struct {
		Path   string `json:"path"`
		Branch string `json:"branch"`
	} `json:"state"`
}

type archivePlan struct {
	Sessions int               `json:"sessions"`
	Repos    []archivePlanRepo `json:"repos"`
	Cron     []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		In   string `json:"in"`
	} `json:"cron"`
	Folders []struct {
		Path string `json:"path"`
	} `json:"folders"`
	Blockers []folderSession `json:"blockers"`
	Holds    []string        `json:"holds"`
}

type archiveOutcome struct {
	Closed  int      `json:"closed"`
	Removed []string `json:"removed"`
	Deleted []string `json:"deleted"`
	Kept    []string `json:"kept"`
}

func startQuietGit(t *testing.T) *fixture {
	t.Helper()
	git := testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json")
	return startSeeded(t, []string{"CLUBMATE_AGENTS_WAKE_DELAY=1h"}, map[string]any{}, nil, git)
}

func (l *landing) settle(t *testing.T) {
	t.Helper()
	for i := range l.repos {
		l.land(t, i)
		l.f.waitStatus(t, l.workspace, l.kids[i].Session, "done")
		l.mergeInto(t, i)
		assert.Equal(t, "merged", l.report(t, i, "merged").State)
	}
	l.f.waitStatus(t, l.workspace, l.owner, "done")
}

func (l *landing) plan(t *testing.T) archivePlan {
	t.Helper()
	var out archivePlan
	require.NoError(t, l.f.run(t, l.workspace, "agents.archive-plan", map[string]any{"session": l.owner}, &out))
	return out
}

func (l *landing) branch(t *testing.T) string {
	t.Helper()
	return git(t, l.kids[0].Worktree, "symbolic-ref", "--short", "HEAD")
}

func (l *landing) archive(t *testing.T, choices ...map[string]any) archiveOutcome {
	t.Helper()
	var out archiveOutcome
	args := map[string]any{"session": l.owner, "choices": choices}
	testutil.Eventually(t, func() bool {
		err := l.f.run(t, l.workspace, "agents.archive", args, &out)
		require.True(t, err == nil || strings.Contains(err.Error(), "is running"), "%v", err)
		return err == nil
	}, wait)
	return out
}

func choose(r archivePlanRepo) map[string]any {
	return map[string]any{"path": r.State.Path, "seen": r.Seen}
}

func hasBranch(t *testing.T, repo, branch string) bool {
	t.Helper()
	return git(t, repo, "branch", "--list", branch) != ""
}

func TestArchiveRemovesADirtyWorktreeOnlyWhenToldAnyway(t *testing.T) {
	t.Parallel()
	f := startQuietGit(t)
	l := f.landing(t, "merge", "pause", 1)
	l.settle(t)
	branch := l.branch(t)
	write(t, filepath.Join(l.kids[0].Worktree, "scratch.go"), "x\n")
	choice := choose(l.plan(t).Repos[0])
	choice["anyway"] = true

	out := l.archive(t, choice)

	assert.Empty(t, out.Kept)
	assert.NoDirExists(t, l.kids[0].Worktree)
	assert.False(t, hasBranch(t, l.repos[0], branch))
}
