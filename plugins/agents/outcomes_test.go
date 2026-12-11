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
