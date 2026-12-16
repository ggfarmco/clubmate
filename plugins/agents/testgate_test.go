package main_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func startTestGate(t *testing.T, graph, test string, rounds int) gateSetup {
	t.Helper()
	f := startEnv(t, nil, map[string]any{}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	var added gateListed
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo, "graph": graph, "test": test, "rounds": rounds}, &added))
	g := gateSetup{f: f, repo: repo, workspace: workspace, lander: f.newLander(t, workspace), worktree: filepath.Join(repo, ".worktrees", "feat"), gate: added.ID}
	git(t, repo, "worktree", "add", "-q", "-b", "feat", g.worktree)
	g.commit(t, "b.go", "two\n")
	return g
}

func (g gateSetup) waitLanderTold(t *testing.T, text string) {
	t.Helper()
	testutil.Eventually(t, func() bool { return g.f.transcriptHas(t, g.workspace, g.lander, text) }, wait)
}

func (g gateSetup) verdicts(t *testing.T) []gateVerdictRow {
	t.Helper()
	var h gateHistory
	require.NoError(t, g.f.run(t, g.workspace, "agents.gate-verdicts", map[string]any{"id": g.gate}, &h))
	return h.Verdicts
}

func TestTestGateFailAsksForChangesAndTheNextRoundTestsTheNewTree(t *testing.T) {
	t.Parallel()
	g := startTestGate(t, "test-gate", "if [ -f bad.go ]; then echo boom; exit 1; fi", 2)
	g.commit(t, "bad.go", "x\n")

	require.ErrorContains(t, g.land(t), "review pending")
	g.waitLanderTold(t, "tests: if [ -f bad.go ]; then echo boom; exit 1; fi failed twice (exit 1)")
	require.ErrorContains(t, g.land(t), "asked for changes")
	git(t, g.worktree, "rm", "-q", "bad.go")
	git(t, g.worktree, "commit", "-qm", "fix")
	require.ErrorContains(t, g.land(t), "review pending")

	g.waitLanderTold(t, "approved by test-gate/tests")
	assert.True(t, slices.ContainsFunc(g.verdicts(t), func(v gateVerdictRow) bool {
		return v.By == "check" && len(v.Findings) == 1 && strings.Contains(v.Findings[0], "boom")
	}))
	require.NoError(t, g.land(t))
}

func TestTestGateRevertPairOnTheBaseCarriesAcrossARestart(t *testing.T) {
	t.Parallel()
	marker := filepath.Join(t.TempDir(), "marker")
	g := startTestGate(t, "test-gate", "echo ran >> "+marker, 0)
	require.ErrorContains(t, g.land(t), "review pending")
	g.waitLanderTold(t, "approved by test-gate/tests")
	write(t, filepath.Join(g.repo, "c.go"), "three\n")
	git(t, g.repo, "add", "c.go")
	git(t, g.repo, "commit", "-qm", "c")
	git(t, g.repo, "revert", "--no-edit", "HEAD")
	g.f.restartPlugin(t, g.workspace)

	require.NoError(t, g.land(t))

	v := g.verdicts(t)
	require.Len(t, v, 2)
	assert.Equal(t, []string{"approved", "carried"}, []string{v[0].Outcome, v[0].By})
	ran, err := os.ReadFile(marker)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(ran), "ran"))
}

func TestFlakyTestGateApprovesAndKeepsTheFirstOutput(t *testing.T) {
	t.Parallel()
	marker := filepath.Join(t.TempDir(), "marker")
	g := startTestGate(t, "test-gate", "test -f "+marker+" || { touch "+marker+"; echo boom; exit 3; }", 2)

	require.ErrorContains(t, g.land(t), "review pending")

	g.waitLanderTold(t, "failed once (exit 3), then passed")
	v := g.verdicts(t)
	require.Len(t, v, 1)
	assert.Equal(t, "approved", v[0].Outcome)
	assert.Contains(t, v[0].Flaky, "boom")
	require.NoError(t, g.land(t))
}

func TestSecondTestRunDoesNotSeeWhatTheFirstOneWrote(t *testing.T) {
	t.Parallel()
	g := startTestGate(t, "test-gate", "grep -q two b.go && test -f golden || { echo two > golden; echo edited >> b.go; echo boom; exit 1; }", 2)

	require.ErrorContains(t, g.land(t), "review pending")

	g.waitLanderTold(t, "failed twice (exit 1)")
}
