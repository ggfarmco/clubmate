package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/provenance"
	"clubmate/plugins/internal/gitrepo"
)

func TestContainsTextWithEndSpacesIsTheSameMatch(t *testing.T) {
	t.Parallel()
	g, err := gateMatchOf(gateAddArgs{Point: gatePointTool, Tool: "Bash", How: "contains", Text: " deploy "})

	require.NoError(t, err)
	assert.True(t, sameTool(g, gateConfig{Tool: "Bash", How: "contains", Text: "deploy"}))
}

func TestDoneGateWroteMatchesThroughSymlink(t *testing.T) {
	t.Parallel()
	root := unitRepo(t)
	notes := unitRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(notes, "superpowers", "plans"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "docs"), 0o700))
	require.NoError(t, os.Symlink(filepath.Join(notes, "superpowers"), filepath.Join(root, "docs", "superpowers")))
	sha, err := provenance.Checkpoint(t.Context(), root, "s1", 1)
	require.NoError(t, err)
	plan := filepath.Join(root, "docs", "superpowers", "plans", "x.md")
	require.NoError(t, os.WriteFile(plan, []byte("plan\n"), 0o600))
	s := unitSession(t, record{ID: "s1", Worktree: root, GateSince: sha}, cpLine(1, sha), editLine(1, "w1", plan))
	anyTurn := gateConfig{ID: "gt_any", Repo: root, Point: gatePointTurn, Sessions: doneSessionsDefault}
	plans := gateConfig{ID: "gt_plans", Repo: root, Point: gatePointTurn, Sessions: doneSessionsDefault, Wrote: []string{"**/plans/*.md"}}
	specs := gateConfig{ID: "gt_specs", Repo: root, Point: gatePointTurn, Sessions: doneSessionsDefault, Wrote: []string{"**/specs/*.md"}}

	wrote := (&app{}).turnWrote(t.Context(), s, snapTree(t, root))

	assert.Equal(t, []string{filepath.Join(notes, "superpowers", "plans", "x.md")}, wrote)
	assert.Equal(t, "gt_plans", doneGate([]gateConfig{anyTurn, specs, plans}, root, s.snapshot(), wrote).ID)
	assert.Nil(t, doneGate([]gateConfig{specs}, root, s.snapshot(), wrote))
}

func TestTurnWroteSpansTurnsSinceRelease(t *testing.T) {
	t.Parallel()
	root := unitRepo(t)
	old := filepath.Join(root, "old.md")
	require.NoError(t, os.WriteFile(old, []byte("old\n"), 0o600))
	before, err := provenance.Checkpoint(t.Context(), root, "s1", 1)
	require.NoError(t, err)
	since, err := provenance.Checkpoint(t.Context(), root, "s1", 2)
	require.NoError(t, err)
	plan := filepath.Join(root, "plans", "a.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(plan), 0o700))
	require.NoError(t, os.WriteFile(plan, []byte("plan\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "scratch.txt"), []byte("x\n"), 0o600))
	outside, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	spec := filepath.Join(outside, "specs", "b.md")
	s := unitSession(t, record{ID: "s1", Worktree: root, GateSince: since},
		cpLine(1, before), editLine(1, "w0", old), `{"turn":1,"kind":"turn_end","payload":{"stopReason":"end_turn"}}`,
		cpLine(2, since), editLine(2, "w1", plan), `{"turn":2,"kind":"turn_end","payload":{"error":"boom"}}`,
		cpLine(3, since),
		`{"turn":3,"kind":"session/update","payload":{"sessionUpdate":"subagent_update","sessionId":"sub-1","title":"spec","state":{"state":"running"}}}`,
		`{"turn":3,"agentSession":"sub-1",`+strings.TrimPrefix(editLine(3, "w2", spec), `{"turn":3,`),
		`{"turn":3,"kind":"turn_end","payload":{"stopReason":"end_turn"}}`,
	)
	want := []string{plan, filepath.Join(root, "scratch.txt"), spec}
	slices.Sort(want)

	assert.Equal(t, want, (&app{}).turnWrote(t.Context(), s, snapTree(t, root)))
}

func snapTree(t *testing.T, root string) string {
	t.Helper()
	tree, _, err := gitrepo.Snapshot(t.Context(), root)
	require.NoError(t, err)
	return tree
}

func unitRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	return repo
}

func unitSession(t *testing.T, rec record, lines ...string) *session {
	t.Helper()
	path := filepath.Join(t.TempDir(), rec.ID+".jsonl")
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	return newSession(rec, newEventLog(path), false, func(string, bool) {})
}

func cpLine(turn int, sha string) string {
	n := strconv.Itoa(turn)
	return `{"turn":` + n + `,"kind":"checkpoint","payload":{"turn":` + n + `,"sha":"` + sha + `"}}`
}

func editLine(turn int, id, path string) string {
	return `{"turn":` + strconv.Itoa(turn) + `,"kind":"session/update","payload":{"sessionUpdate":"tool_call","toolCallId":"` + id + `","kind":"edit","status":"completed","locations":[{"path":"` + path + `"}]}}`
}

func TestDoneGateHoldsWhenTheWorktreeCannotBeSnapshotted(t *testing.T) {
	t.Parallel()
	plans := gateConfig{ID: "gt_plans", Repo: "/r", Point: gatePointTurn, Sessions: doneSessionsDefault, Wrote: []string{"**/plans/*.md"}}
	rec := record{ID: "a", Worktree: "/r"}

	assert.Nil(t, heldGate([]gateConfig{plans}, "/r", rec, nil, true))
	assert.Equal(t, "gt_plans", heldGate([]gateConfig{plans}, "/r", rec, nil, false).ID)
}

func TestUnreadHoldKeepsItsGateAfterARestart(t *testing.T) {
	t.Parallel()
	repo := unitRepo(t)
	dir := t.TempDir()
	(&app{stateDir: dir}).keepLastGates([]gateConfig{{ID: "gt_done", Repo: repo, Point: gatePointTurn, Sessions: doneSessionsDefault}})
	rec := record{ID: "a", Worktree: repo}
	down := errors.New("storage down")
	gateOf := func(p donePlan) string {
		if p.held == nil {
			return ""
		}
		return p.held.Gate
	}

	restarted := &app{stateDir: dir}
	unknown := &app{stateDir: t.TempDir()}
	tried := []time.Time{time.Now(), time.Now()}

	assert.Equal(t, "gt_done", gateOf(restarted.unreadPlan(t.Context(), nil, rec, restarted.lastGatesRead(), false, down)))
	kept := unknown.unreadPlan(t.Context(), &heldTurn{Gate: "gt_old", Round: 1, Unread: true, Tried: tried}, rec, unknown.lastGatesRead(), false, down).held
	require.NotNil(t, kept)
	assert.Equal(t, []string{"gt_old", "", ""}, []string{kept.Gate, kept.Graph, kept.Name})
	assert.NotEmpty(t, kept.Request)
}

func TestUnreadHoldInASubmoduleIsUnderItsOwnRepo(t *testing.T) {
	t.Parallel()
	super, module := unitRepo(t), unitRepo(t)
	out, err := exec.Command("git", "-C", super, "-c", "protocol.file.allow=always", "submodule", "add", "-q", module, "sub").CombinedOutput()
	require.NoError(t, err, string(out))
	sub := filepath.Join(super, "sub")
	gates := []gateConfig{
		{ID: "gt_super", Repo: super, Point: gatePointTurn, Sessions: doneSessionsDefault},
		{ID: "gt_sub", Repo: sub, Point: gatePointTurn, Sessions: doneSessionsDefault},
	}

	h := (&app{}).unreadPlan(t.Context(), nil, record{ID: "a", Worktree: sub}, &gates, true, errors.New("bad")).held

	require.NotNil(t, h)
	assert.Equal(t, []string{"gt_sub", "sub"}, []string{h.Gate, h.ReadRepo})
}
