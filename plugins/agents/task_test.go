package main_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

type taskRecord struct {
	Slug  string     `json:"slug"`
	Repos []taskRepo `json:"repos"`
}

type taskRepo struct {
	Path    string `json:"path"`
	Order   int    `json:"order"`
	LandsBy string `json:"landsBy"`
	Source  string `json:"source"`
}

func (f *fixture) declareTask(t *testing.T, workspace, caller string, slug string, repos ...map[string]any) error {
	t.Helper()
	return f.runFrom(t, workspace, caller, "agents.task", map[string]any{"slug": slug, "repos": repos}, nil)
}

func (f *fixture) taskParent(t *testing.T, workspace, repo string) string {
	t.Helper()
	parent := f.doneSession(t, workspace)
	require.NoError(t, f.declareTask(t, workspace, parent, "pause", map[string]any{"path": repo, "order": 1, "landsBy": "branch", "source": "s"}))
	return parent
}

func TestTaskKeepsOrderAcrossRestart(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	first, second := newRepo(t), newRepo(t)
	workspace := f.workspace(t, first)
	session := f.doneSession(t, workspace)

	require.NoError(t, f.declareTask(t, workspace, session, "campaign-pause",
		map[string]any{"path": second, "order": 2, "landsBy": "merge", "source": "the plan"},
		map[string]any{"path": first, "order": 1, "landsBy": "pr", "source": "its CLAUDE.md"},
	))
	f.restartPlugin(t, workspace)

	got := f.session(t, workspace, session).Task
	require.NotNil(t, got)
	assert.Equal(t, "campaign-pause", got.Slug)
	assert.Equal(t, []taskRepo{
		{Path: first, Order: 1, LandsBy: "pr", Source: "its CLAUDE.md"},
		{Path: second, Order: 2, LandsBy: "merge", Source: "the plan"},
	}, got.Repos)
}

func TestTaskRefusesWhatDoesNotFit(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	session := f.doneSession(t, workspace)
	tests := []struct {
		name  string
		slug  string
		repos []map[string]any
	}{
		{"unknown landing rule", "x", []map[string]any{{"path": repo, "order": 1, "landsBy": "force-push", "source": "s"}}},
		{"relative path", "x", []map[string]any{{"path": "ads", "order": 1, "landsBy": "pr", "source": "s"}}},
		{"bad slug", "a..b", []map[string]any{{"path": repo, "order": 1, "landsBy": "pr", "source": "s"}}},
		{"no repos", "x", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Error(t, f.declareTask(t, workspace, session, tt.slug, tt.repos...))

			assert.Nil(t, f.session(t, workspace, session).Task)
		})
	}
}

func TestRepoChildCorrectsOnlyItsOwnRule(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	first, second := newRepo(t), newRepo(t)
	workspace := f.workspace(t, first)
	_, err := f.h.Svc.AddRepo(t.Context(), workspace, second, contract.FolderMeta{})
	require.NoError(t, err)
	parent := f.doneSession(t, workspace)
	require.NoError(t, f.declareTask(t, workspace, parent, "pause",
		map[string]any{"path": first, "order": 1, "landsBy": "merge", "source": "the plan"},
		map[string]any{"path": second, "order": 2, "landsBy": "merge", "source": "the plan"},
	))
	var kid child
	require.NoError(t, f.runFrom(t, workspace, parent, "agents.new", map[string]any{"kind": "feature", "size": "S", "repo": second, "slug": "pause"}, &kid))

	require.NoError(t, f.declareTask(t, workspace, kid.Session, "pause", map[string]any{"path": second, "landsBy": "pr", "source": "its CLAUDE.md"}))
	require.Error(t, f.declareTask(t, workspace, kid.Session, "pause", map[string]any{"path": first, "landsBy": "pr", "source": "its CLAUDE.md"}))
	plain := f.newChild(t, workspace, parent, map[string]any{}).Session
	require.Error(t, f.declareTask(t, workspace, plain, "pause", map[string]any{"path": second, "landsBy": "branch", "source": "a guess"}))

	got := f.session(t, workspace, parent).Task
	require.NotNil(t, got)
	assert.Equal(t, []taskRepo{
		{Path: first, Order: 1, LandsBy: "merge", Source: "the plan"},
		{Path: second, Order: 2, LandsBy: "pr", Source: "its CLAUDE.md"},
	}, got.Repos)
}

func TestAgentStartsARepoChildOnlyForARepoOfItsTask(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	workspace, first, second := f.twoFolders(t)
	parent := f.doneSession(t, workspace)
	args := map[string]any{"repo": second, "slug": "pause", "kind": "feature", "size": "S"}

	err := f.runFrom(t, workspace, parent, "agents.new", args, nil)
	require.ErrorContains(t, err, "agents_task")
	require.NoError(t, f.declareTask(t, workspace, parent, "pause", map[string]any{"path": first, "order": 1, "landsBy": "pr", "source": "s"}))
	require.ErrorContains(t, f.runFrom(t, workspace, parent, "agents.new", args, nil), "agents_task")
	require.NoError(t, f.declareTask(t, workspace, parent, "pause", map[string]any{"path": second, "order": 1, "landsBy": "pr", "source": "s"}))

	require.NoError(t, f.runFrom(t, workspace, parent, "agents.new", args, nil))
}

func TestTaskDeclaredInATurnSteersTheOrchestratorRules(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{"steering": true, "prompt": []map[string]any{{"sleep": 3000}}})
	workspace, first, second := f.twoFolders(t)
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "one")
	f.waitCall(t, "session/prompt", func(fakeCall) bool { return true })

	require.NoError(t, f.declareTask(t, workspace, parent, "pause", map[string]any{"path": first, "order": 1, "landsBy": "merge", "source": "s"}))
	require.NoError(t, f.declareTask(t, workspace, parent, "pause", map[string]any{"path": first, "order": 1, "landsBy": "merge", "source": "s"}, map[string]any{"path": second, "order": 2, "landsBy": "merge", "source": "s"}))

	steered := f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.HasPrefix(promptText(t, c), "[Clubmate orchestrator of a task]") })
	assert.Contains(t, promptText(t, steered), "finish mode")
	f.waitStatus(t, workspace, parent, "done")
	assert.Len(t, f.calls(t, "_session/steering"), 1)
}
