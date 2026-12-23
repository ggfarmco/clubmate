package main_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type gateSetup struct {
	f         *fixture
	repo      string
	workspace string
	lander    string
	worktree  string
	release   string
	gate      string
}

func startGate(t *testing.T) gateSetup {
	t.Helper()
	return startGateWith(t, "", "")
}

func startGateWith(t *testing.T, name, graph string) gateSetup {
	t.Helper()
	return startGateEnv(t, nil, name, graph)
}

func startGateEnv(t *testing.T, env []string, name, graph string) gateSetup {
	t.Helper()
	release := filepath.Join(t.TempDir(), "release")
	return startGateReview(t, env, name, graph, release, map[string]any{"match": "Clubmate land review", "wait": release})
}

func startGateReview(t *testing.T, env []string, name, graph, release string, review map[string]any, dirs ...string) gateSetup {
	t.Helper()
	f := startEnv(t, env, map[string]any{"prompt": []map[string]any{review}}, append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json")}, dirs...)...)
	repo := newRepo(t)
	args := map[string]any{"repo": repo}
	if name != "" {
		writeGraph(t, repo, name, graph)
		git(t, repo, "add", ".")
		git(t, repo, "commit", "-qm", "graph "+name)
		args["graph"] = name
	}
	workspace := f.workspace(t, repo)
	var added gateListed
	require.NoError(t, f.run(t, workspace, "agents.gate-add", args, &added))
	g := gateSetup{f: f, repo: repo, workspace: workspace, lander: f.newLander(t, workspace), worktree: filepath.Join(repo, ".worktrees", "feat"), release: release, gate: added.ID}
	git(t, repo, "worktree", "add", "-q", "-b", "feat", g.worktree)
	g.commit(t, "b.go", "two\n")
	return g
}

func writeGraph(t *testing.T, dir, name, graph string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".clubmate", "graphs"), 0o755))
	write(t, filepath.Join(dir, ".clubmate", "graphs", name+".json"), graph)
}

func (g gateSetup) commit(t *testing.T, file, content string) {
	t.Helper()
	write(t, filepath.Join(g.worktree, file), content)
	git(t, g.worktree, "add", ".")
	git(t, g.worktree, "commit", "-qm", "work on "+file)
}

func (g gateSetup) land(t *testing.T) error {
	t.Helper()
	return g.f.runAs(t, g.workspace, g.lander, "git.land", map[string]any{"path": g.worktree, "message": "feat: b"}, nil)
}

func (g gateSetup) reviewer(t *testing.T) record {
	t.Helper()
	var got record
	testutil.Eventually(t, func() bool {
		var list []record
		if err := g.f.run(t, g.workspace, "agents.sessions", map[string]any{}, &list); err != nil {
			t.Logf("agents.sessions: %v", err)
			return false
		}
		i := slices.IndexFunc(list, func(r record) bool {
			return r.GateFor != nil && r.GateFor.Lander == g.lander && r.GateFor.Verdict && r.Status != "closed"
		})
		if i < 0 {
			return false
		}
		got = list[i]
		return true
	}, wait)
	return got
}

func (g gateSetup) verdict(t *testing.T, outcome string, findings ...string) {
	t.Helper()
	r := g.reviewer(t)
	require.NoError(t, g.f.runAs(t, g.workspace, r.ID, "agents.land-verdict", map[string]any{"tree": r.GateFor.Tree, "outcome": outcome, "findings": findings}, nil))
}

func TestLandWithoutVerdictStartsReviewAndRefuses(t *testing.T) {
	t.Parallel()
	g := startGate(t)
	main := git(t, g.repo, "rev-parse", "main")

	err := g.land(t)

	require.ErrorContains(t, err, "review pending")
	r := g.reviewer(t)
	assert.Equal(t, "opus", r.StartModel)
	assert.Contains(t, r.DisallowedTools, "Edit")
	assert.Equal(t, main, git(t, g.repo, "rev-parse", "main"))
}
