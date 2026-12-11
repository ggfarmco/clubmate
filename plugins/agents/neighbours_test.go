package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const neighboursHead = "[Clubmate neighbours]"

func startNeighbours(t *testing.T, gates ...string) *fixture {
	t.Helper()
	steps := []map[string]any{
		{"match": "touch-a", "run": "echo x >> a.go"},
		{"match": "commit-a", "run": "echo x >> a.go && git commit -qam x"},
	}
	for _, g := range gates {
		steps = append(steps, map[string]any{"match": "hold-" + filepath.Base(g), "wait": g})
	}
	return startEnv(t, []string{"CLUBMATE_AGENTS_TOUCHED_AGE=0s"}, map[string]any{"resume": true, "prompt": steps}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
}

func (f *fixture) topLevel(t *testing.T, workspace, branch, prompt string) child {
	t.Helper()
	var out child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"branch": branch, "title": branch, "prompt": prompt}, &out))
	f.waitStatus(t, workspace, out.Session, "done")
	return out
}

func allBlocks(t *testing.T, c fakeCall) string {
	t.Helper()
	var p struct {
		Prompt []struct {
			Text string `json:"text"`
		} `json:"prompt"`
	}
	require.NoError(t, json.Unmarshal(c.Params, &p))
	var out []string
	for _, b := range p.Prompt {
		out = append(out, b.Text)
	}
	return strings.Join(out, "\n")
}

func (f *fixture) neighbourBlocks(t *testing.T, agentID string) []string {
	t.Helper()
	var out []string
	for _, c := range f.calls(t, "session/prompt") {
		if !strings.Contains(string(c.Params), agentID) {
			continue
		}
		text := allBlocks(t, c)
		if i := strings.Index(text, neighboursHead); i >= 0 {
			out = append(out, text[i:])
		} else {
			out = append(out, "")
		}
	}
	return out
}

func TestNeighboursBlockFromSecondPromptOnlyNewPairs(t *testing.T) {
	t.Parallel()
	f := startNeighbours(t)
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	self := f.topLevel(t, workspace, "self", "touch-a")
	other := f.topLevel(t, workspace, "other", "touch-a")
	selfID := f.agentID(t, workspace, self.Session)
	mb := git(t, repo, "rev-parse", "main")

	f.prompt(t, workspace, self.Session, "next")
	f.waitStatus(t, workspace, self.Session, "done")
	f.restartPlugin(t, workspace)
	f.prompt(t, workspace, self.Session, "next")
	f.waitStatus(t, workspace, self.Session, "done")
	write(t, filepath.Join(self.Worktree, "b.go"), "s\n")
	write(t, filepath.Join(other.Worktree, "b.go"), "o\n")
	f.prompt(t, workspace, self.Session, "next")
	f.waitStatus(t, workspace, self.Session, "done")

	got := f.neighbourBlocks(t, selfID)
	require.Len(t, got, 4)
	assert.Empty(t, got[0])
	assert.Equal(t, `[Clubmate neighbours] Open sessions change files that you change: "other" (session `+other.Session+`, branch other): a.go. Before you edit these files, read their version: git -C `+other.Worktree+` diff `+mb+` -- a.go. Do not edit their worktree. If your changes clash, tell the user in your report.`, got[1])
	assert.Empty(t, got[2])
	assert.Contains(t, got[3], `"other" (session `+other.Session+`, branch other): b.go. Before you edit these files, read their version: `+other.Worktree+`/b.go (new, not committed).`)
}

func TestNeighboursToldOnlyAfterPromptReachedAgent(t *testing.T) {
	t.Parallel()
	steps := []map[string]any{
		{"match": "touch-a", "run": "echo x >> a.go"},
		{"match": "boom", "fail": "Internal error: API Error: 500 Internal server error", "errorKind": "server_error"},
	}
	f := startEnv(t, []string{"CLUBMATE_AGENTS_TOUCHED_AGE=0s"}, map[string]any{"resume": true, "prompt": steps}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	self := f.topLevel(t, workspace, "self", "touch-a")
	other := f.topLevel(t, workspace, "other", "touch-a")
	selfID := f.agentID(t, workspace, self.Session)

	f.prompt(t, workspace, self.Session, "boom")
	f.waitStatus(t, workspace, self.Session, "error")
	f.prompt(t, workspace, self.Session, "next")
	f.waitStatus(t, workspace, self.Session, "done")

	got := f.neighbourBlocks(t, selfID)
	require.Len(t, got, 3)
	assert.Contains(t, got[1], other.Session)
	assert.Equal(t, got[1], got[2])
}
