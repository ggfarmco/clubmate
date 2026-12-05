package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type outcomeRow struct {
	Session       string  `json:"session"`
	Parent        string  `json:"parent"`
	Kind          string  `json:"kind"`
	Size          string  `json:"size"`
	Arm           string  `json:"arm"`
	ArmBy         string  `json:"armBy"`
	Model         string  `json:"model"`
	Turns         int     `json:"turns"`
	Cost          float64 `json:"cost"`
	ReviewersCost float64 `json:"reviewersCost"`
	CostToLanding float64 `json:"costToLanding"`
	Prompts       struct {
		Clubmate string `json:"clubmate"`
		Repo     string `json:"repo"`
	} `json:"prompts"`
	PromptArms map[string]string `json:"promptArms"`
	Landing    *struct {
		Lander    string   `json:"lander"`
		Builder   string   `json:"builder"`
		Fixers    []string `json:"fixers"`
		Squash    string   `json:"squash"`
		Into      string   `json:"into"`
		Rounds    int      `json:"rounds"`
		Reviewers []string `json:"reviewers"`
		QueueWait float64  `json:"queueWait"`
	} `json:"landing"`
}

type expListed struct {
	ID  string `json:"id"`
	Exp struct {
		Kind  string `json:"kind"`
		Size  string `json:"size"`
		Arm   string `json:"arm"`
		ArmBy string `json:"armBy"`
	} `json:"exp"`
}

func usageCost(match string, amount float64) map[string]any {
	return map[string]any{"match": match, "update": map[string]any{"sessionUpdate": "usage_update", "used": 10, "size": 100, "cost": map[string]any{"amount": amount, "currency": "USD"}}}
}

func (f *fixture) outcome(t *testing.T, workspace, session string, ready func(outcomeRow) bool) outcomeRow {
	t.Helper()
	var got outcomeRow
	testutil.Eventually(t, func() bool {
		var out struct {
			Outcomes []outcomeRow `json:"outcomes"`
		}
		if f.run(t, workspace, "agents.outcomes", map[string]any{}, &out) != nil {
			return false
		}
		i := slices.IndexFunc(out.Outcomes, func(r outcomeRow) bool { return r.Session == session })
		if i < 0 || !ready(out.Outcomes[i]) {
			return false
		}
		got = out.Outcomes[i]
		return true
	}, wait)
	return got
}

func TestOutcomeBindsLandingToChildBuilderWithReviewCost(t *testing.T) {
	t.Parallel()
	release := filepath.Join(t.TempDir(), "release")
	landed := filepath.Join(t.TempDir(), "landed")
	f := start(t, map[string]any{
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "opus", "options": []map[string]string{{"value": "opus", "name": "Opus"}, {"value": "fable", "name": "Fable"}}},
		},
		"prompt": []map[string]any{
			usageCost("[exp", 2),
			usageCost("Clubmate land review", 0.5),
			{"match": "Clubmate land review", "wait": release},
			{"match": "Call git_land again", "wait": landed},
		},
	}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo}, nil))
	parent := f.newLander(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "[exp kind=feature size=M arm=opus/high]\nbuild it", "kind": "feature", "size": "M"})
	f.waitStatus(t, workspace, kid.Session, "done")
	helper := f.newChild(t, workspace, kid.Session, map[string]any{"prompt": "help"})
	require.Equal(t, kid.Worktree, helper.Worktree)
	f.waitStatus(t, workspace, helper.Session, "done")
	f.waitRecord(t, workspace, kid.Session, "woken by its helper and done", func(r record) bool { return r.Turns >= 2 && r.Status == "done" })
	write(t, filepath.Join(kid.Worktree, "c.go"), "c\n")
	git(t, kid.Worktree, "add", ".")
	git(t, kid.Worktree, "commit", "-qm", "c")
	land := func() error {
		return f.runAs(t, workspace, parent, "git.land", map[string]any{"path": kid.Worktree, "message": "feat: c"}, nil)
	}
	require.ErrorContains(t, land(), "review pending")
	g := gateSetup{f: f, workspace: workspace, lander: parent}
	reviewer := g.reviewer(t).ID
	g.verdict(t, "approved")
	require.NoError(t, land())
	write(t, landed, "")
	squash := git(t, repo, "rev-parse", "main")
	f.waitStatus(t, workspace, kid.Session, "closed")
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": kid.Session}, nil))

	row := f.outcome(t, workspace, kid.Session, func(r outcomeRow) bool {
		return r.Landing != nil && r.ReviewersCost > 0 && f.session(t, workspace, kid.Session).ID == ""
	})

	assert.Equal(t, parent, row.Parent)
	assert.Equal(t, []string{"feature", "M", "opus/high", "opus"}, []string{row.Kind, row.Size, row.Arm, row.Model})
	assert.InDelta(t, 2, row.Cost, 1e-9)
	assert.InDelta(t, 4.5, row.CostToLanding, 1e-9)
	assert.Equal(t, parent, row.Landing.Lander)
	assert.Equal(t, kid.Session, row.Landing.Builder)
	assert.Equal(t, []string{helper.Session}, row.Landing.Fixers)
	assert.Equal(t, squash, row.Landing.Squash)
	assert.Equal(t, "main", row.Landing.Into)
	assert.Equal(t, 1, row.Landing.Rounds)
	assert.Contains(t, row.Landing.Reviewers, reviewer)
	var blamed struct {
		Attributions []struct {
			Builder string `json:"builder"`
		} `json:"attributions"`
	}
	require.NoError(t, f.run(t, workspace, "agents.blame", map[string]any{"commit": squash, "cwd": repo}, &blamed))
	require.Len(t, blamed.Attributions, 1)
	assert.Equal(t, kid.Session, blamed.Attributions[0].Builder)
}

func TestOutcomeAutoModelPicksAnArmOrTheKindsSettledModelAndCountsOnlyPicked(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "opus", "name": "Opus"}, {"value": "sonnet", "name": "Sonnet"}, {"value": "fable", "name": "Fable"}}},
		},
	})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")

	auto := f.newChild(t, workspace, parent, map[string]any{"prompt": "go", "model": "auto", "kind": "feature", "size": "S"}).Session
	fable := f.newChild(t, workspace, parent, map[string]any{"prompt": "go", "model": "fable", "kind": "review"}).Session
	fix := f.newChild(t, workspace, parent, map[string]any{"prompt": "go", "model": "auto", "kind": "fix", "size": "S"}).Session
	f.waitStatus(t, workspace, auto, "done")
	f.waitStatus(t, workspace, fable, "done")
	f.waitStatus(t, workspace, fix, "done")

	var listed []expListed
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &listed))
	i := slices.IndexFunc(listed, func(r expListed) bool { return r.ID == auto })
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, []string{"feature", "S", "auto"}, []string{listed[i].Exp.Kind, listed[i].Exp.Size, listed[i].Exp.ArmBy})
	assert.Contains(t, []string{"opus", "sonnet"}, listed[i].Exp.Arm)

	row := f.outcome(t, workspace, auto, func(r outcomeRow) bool { return r.Model == r.Arm })
	assert.Equal(t, []string{"feature", "S", listed[i].Exp.Arm, "auto"}, []string{row.Kind, row.Size, row.Arm, row.ArmBy})
	kept := f.outcome(t, workspace, fable, func(r outcomeRow) bool { return r.Model == "fable" })
	assert.Equal(t, []string{"review", "fable", "caller"}, []string{kept.Kind, kept.Arm, kept.ArmBy})
	settled := f.outcome(t, workspace, fix, func(r outcomeRow) bool { return r.Model == "sonnet" })
	assert.Equal(t, []string{"fix", "sonnet", "settled"}, []string{settled.Kind, settled.Arm, settled.ArmBy})
	var out struct {
		Arms []struct {
			Kind string `json:"kind"`
			Size string `json:"size"`
			Arm  string `json:"arm"`
			N    int    `json:"n"`
		} `json:"arms"`
	}
	require.NoError(t, f.run(t, workspace, "agents.outcomes", map[string]any{}, &out))
	require.Len(t, out.Arms, 1)
	assert.Equal(t, []any{"feature", "S", row.Arm, 1}, []any{out.Arms[0].Kind, out.Arms[0].Size, out.Arms[0].Arm, out.Arms[0].N})
}

func TestOutcomeKeepsThePromptVersionsTheSessionStartedWith(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	repo := newRepo(t)
	write(t, filepath.Join(repo, "CLAUDE.md"), "rules\n")
	workspace := f.workspace(t, repo)
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "go"}).Session
	f.waitStatus(t, workspace, kid, "done")
	sum := sha256.Sum256([]byte("CLAUDE.md\x00rules\n\x00"))
	want := hex.EncodeToString(sum[:])[:12]

	write(t, filepath.Join(repo, "CLAUDE.md"), "other rules\n")
	f.restartPlugin(t, workspace)

	row := f.outcome(t, workspace, kid, func(r outcomeRow) bool { return r.Prompts.Clubmate != "" })
	assert.Equal(t, want, row.Prompts.Repo)
}

func TestOutcomeKeepsCostAfterSessionIsDeleted(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{usageCost("[exp", 1), usageCost("[exp", 1.25)}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "[exp kind=fix size=S arm=sonnet/low]\ngo", "kind": "fix", "size": "S"}).Session
	f.waitStatus(t, workspace, kid, "done")

	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": kid}, nil))

	row := f.outcome(t, workspace, kid, func(outcomeRow) bool { return f.session(t, workspace, kid).ID == "" })
	assert.Equal(t, "fix", row.Kind)
	assert.InDelta(t, 1.25, row.Cost, 1e-9)
}

func TestOutcomeIndexLandingIsBuiltByTheLander(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	lander := f.newLander(t, workspace)
	f.newSession(t, workspace)
	write(t, filepath.Join(repo, "x.go"), "x\n")
	git(t, repo, "add", ".")

	require.NoError(t, f.runAs(t, workspace, lander, "git.land", map[string]any{"path": repo, "mode": "index", "message": "feat: x"}, nil))

	row := f.outcome(t, workspace, lander, func(r outcomeRow) bool { return r.Landing != nil })
	assert.Equal(t, lander, row.Landing.Builder)
	assert.Empty(t, row.Landing.Fixers)
}

func TestOutcomeHandedOffChildLandsInItsArmAndTreeOnce(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{
		"configs": []map[string]any{
			{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "opus", "name": "Opus"}, {"value": "sonnet", "name": "Sonnet"}}},
		},
		"prompt": []map[string]any{usageCost("[Clubmate handoff]", 3), usageCost("build it", 2)},
	})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	parent := f.newLander(t, workspace)
	f.prompt(t, workspace, parent, "orchestrate")
	f.waitStatus(t, workspace, parent, "done")
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "c1", "prompt": "build it", "model": "auto", "kind": "feature", "size": "S"})
	f.waitBranchChildDone(t, workspace, kid.Session)
	var handed, lander struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": kid.Session}, &handed))
	f.waitStatus(t, workspace, handed.Session, "done")
	var handoffErr error
	testutil.Eventually(t, func() bool {
		handoffErr = f.run(t, workspace, "agents.handoff", map[string]any{"session": parent}, &lander)
		return handoffErr == nil || !strings.Contains(handoffErr.Error(), "stop the session's running turn")
	}, 30*time.Second)
	require.NoError(t, handoffErr)
	f.waitStatus(t, workspace, lander.Session, "done")
	require.NoError(t, f.run(t, workspace, "agents.config", map[string]any{"session": lander.Session, "id": "finish", "value": "merge"}, nil))
	var listed []expListed
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &listed))
	exp := func(id string) any {
		return listed[slices.IndexFunc(listed, func(r expListed) bool { return r.ID == id })].Exp
	}
	assert.Equal(t, exp(kid.Session), exp(handed.Session))
	write(t, filepath.Join(kid.Worktree, "c.go"), "c\n")
	git(t, kid.Worktree, "add", ".")
	git(t, kid.Worktree, "commit", "-qm", "c")

	require.NoError(t, f.runAs(t, workspace, lander.Session, "git.land", map[string]any{"path": kid.Worktree, "message": "feat: c"}, nil))

	var out struct {
		Arms []struct {
			N                 int     `json:"n"`
			Landed            int     `json:"landed"`
			MeanCostToLanding float64 `json:"meanCostToLanding"`
		} `json:"arms"`
		Trees []struct {
			Root         string `json:"root"`
			Children     int    `json:"children"`
			MainLandings int    `json:"mainLandings"`
		} `json:"trees"`
	}
	testutil.Eventually(t, func() bool {
		return f.run(t, workspace, "agents.outcomes", map[string]any{}, &out) == nil && len(out.Arms) == 1 && out.Arms[0].Landed == 1
	}, wait)
	assert.Equal(t, 1, out.Arms[0].N)
	first := f.outcome(t, workspace, kid.Session, func(outcomeRow) bool { return true })
	last := f.outcome(t, workspace, handed.Session, func(r outcomeRow) bool { return r.Landing != nil })
	assert.Equal(t, []float64{2, 5}, []float64{first.Cost, last.Cost})
	assert.InDelta(t, 7, out.Arms[0].MeanCostToLanding, 1e-9)
	assert.InDelta(t, 7, last.CostToLanding, 1e-9)
	require.Len(t, out.Trees, 1)
	assert.Equal(t, []any{parent, 1, 1}, []any{out.Trees[0].Root, out.Trees[0].Children, out.Trees[0].MainLandings})
}
