package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type phoneTranscript struct {
	Request *sdui.Node `json:"request"`
	Repos   *sdui.Node `json:"repos"`
	Entries []struct {
		Kind string `json:"kind"`
		AFK  *struct {
			Detail string `json:"detail"`
			Remove string `json:"remove"`
		} `json:"afk"`
	} `json:"entries"`
}

type phoneSession struct {
	Requests []string `json:"requests"`
	TaskRows []struct {
		Name    string `json:"name"`
		Session string `json:"session"`
		Word    string `json:"word"`
		Tone    string `json:"tone"`
		Connect bool   `json:"connect"`
	} `json:"taskRows"`
	TaskBadge      string `json:"taskBadge"`
	Archivable     bool   `json:"archivable"`
	TaskFinished   bool   `json:"taskFinished"`
	PendingSummary *struct {
		Lead    string `json:"lead"`
		Subject string `json:"subject"`
	} `json:"pendingSummary"`
}

func (f *fixture) phoneTranscript(t *testing.T, workspace, session string) phoneTranscript {
	t.Helper()
	var out phoneTranscript
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session, "compact": true}, &out))
	return out
}

func (f *fixture) phoneSession(t *testing.T, workspace, session string) phoneSession {
	t.Helper()
	var out []phoneSession
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": session}, &out))
	require.Len(t, out, 1)
	return out[0]
}

func TestConnectAnswerFromAStaleCardChangesNothing(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	first, a, b := newRepo(t), newRepo(t), newRepo(t)
	workspace := f.workspace(t, first)
	asker := f.doneSession(t, workspace)
	both := f.connect(t, workspace, asker, map[string]any{"path": a}, map[string]any{"path": b})
	seen := f.phoneTranscript(t, workspace, asker).Request.Props["seen"]
	other := f.doneSession(t, workspace)
	one := f.connect(t, workspace, other, map[string]any{"path": a})
	require.NoError(t, f.answerConnect(t, workspace, one.Request, connectAnswer{"path": a, "action": "connect"}))

	err := f.run(t, workspace, "agents.connect-answer", map[string]any{"request": both.Request, "seen": seen, "answers": []connectAnswer{{"path": b, "action": "connect"}}}, nil)

	require.ErrorContains(t, err, "changed since you saw it")
	assert.NotContains(t, f.folderPaths(t, workspace), b)
}

func TestLandCommitsFollowTheLiveTipAndAMovedBranchRefusesTheMerge(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	l := f.landing(t, "ask", "pause", 1)
	l.report(t, 0, "ready")
	ready := l.waitState(t, 0, "ready")
	var saw struct {
		Tip     string `json:"tip"`
		Detail  string `json:"detail"`
		Commits []struct {
			Title string `json:"title"`
		} `json:"commits"`
	}
	require.NoError(t, f.run(t, l.workspace, "agents.land-commits", map[string]any{"request": ready.Request}, &saw))
	stale := saw.Tip
	write(t, filepath.Join(l.kids[0].Worktree, "more.go"), "more\n")
	git(t, l.kids[0].Worktree, "add", ".")
	git(t, l.kids[0].Worktree, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "one more")

	require.NoError(t, f.run(t, l.workspace, "agents.land-commits", map[string]any{"request": ready.Request}, &saw))
	assert.Equal(t, "one more", saw.Commits[0].Title)
	assert.Len(t, saw.Commits, 2)
	assert.Contains(t, saw.Detail, "2 commits")

	err := f.run(t, l.workspace, "agents.land-answer", map[string]any{"request": ready.Request, "action": "merge", "tip": stale}, nil)
	require.ErrorContains(t, err, "changed since you saw it")
	assert.Equal(t, ready.Request, l.repo(t, 0).Request)

	require.NoError(t, f.run(t, l.workspace, "agents.land-answer", map[string]any{"request": ready.Request, "action": "merge"}, nil), "the Mac sends no tip")
}

func TestArchiveFromAStalePlanDoesNothing(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	l := f.landing(t, "merge", "pause", 1)
	l.settle(t)
	l.waitOwnerWoken(t)
	testutil.Eventually(t, func() bool {
		s := f.phoneSession(t, l.workspace, l.owner)
		return s.Archivable && s.TaskFinished
	}, wait)
	raw := map[string]any{}
	require.NoError(t, f.run(t, l.workspace, "agents.archive-plan", map[string]any{"session": l.owner}, &raw))
	plan := l.plan(t)
	write(t, filepath.Join(l.kids[0].Worktree, "scratch.go"), "x\n")

	err := f.run(t, l.workspace, "agents.archive", map[string]any{"session": l.owner, "seen": raw["seen"], "choices": []map[string]any{choose(plan.Repos[0])}}, nil)

	require.ErrorContains(t, err, "changed since you saw the plan")
	assert.DirExists(t, l.kids[0].Worktree)
	assert.NotEqual(t, "closed", f.session(t, l.workspace, l.owner).Status)
}

func TestResendWithTheSameKeyGetsTheFirstResult(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{"resume": true})
	l := f.landing(t, "merge", "pause", 1)
	l.settle(t)
	plan := l.plan(t)
	args := map[string]any{"session": l.owner, "key": "phone-1", "choices": []map[string]any{choose(plan.Repos[0])}}
	var first, again archiveOutcome
	testutil.Eventually(t, func() bool {
		err := f.run(t, l.workspace, "agents.archive", args, &first)
		require.True(t, err == nil || strings.Contains(err.Error(), "is running"), "%v", err)
		return err == nil
	}, wait)
	require.Equal(t, 2, first.Closed)
	f.restartPlugin(t, l.workspace)

	require.NoError(t, f.run(t, l.workspace, "agents.archive", args, &again))

	assert.Equal(t, first, again)
}

func TestAConnectResendWithItsKeyIsNotRefused(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	first, other := newRepo(t), newRepo(t)
	workspace := f.workspace(t, first)
	session := f.doneSession(t, workspace)
	res := f.connect(t, workspace, session, map[string]any{"path": other})
	args := map[string]any{"request": res.Request, "key": "phone-2", "answers": []connectAnswer{{"path": other, "action": "connect"}}}

	require.NoError(t, f.run(t, workspace, "agents.connect-answer", args, nil))
	require.NoError(t, f.run(t, workspace, "agents.connect-answer", args, nil))

	assert.Contains(t, f.folderPaths(t, workspace), other)
	require.ErrorContains(t, f.answerConnect(t, workspace, res.Request, connectAnswer{"path": other, "action": "connect"}), "already answered")
}

func TestADeletedWorkspaceReachesAClientAsStale(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	l := f.landing(t, "merge", "pause", 1)
	l.settle(t)
	require.NoError(t, f.h.Svc.DeleteWorkspace(t.Context(), l.workspace))

	err := f.run(t, l.workspace, "agents.archive", map[string]any{"session": l.owner, "seen": "x"}, nil)

	var remote *rpc.RemoteError
	require.ErrorAs(t, err, &remote)
	assert.Equal(t, contract.ReasonStale, contract.ReasonIn(&remote.Data), remote.Message)
}

func TestSessionWithoutATaskGetsNoTaskFields(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	session := f.doneSession(t, workspace)

	var raw []map[string]any
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": session}, &raw))
	var tr map[string]any
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &tr))

	for _, key := range []string{"taskRows", "taskBadge", "archivable", "requests"} {
		assert.NotContains(t, raw[0], key)
	}
	assert.NotContains(t, tr, "request")
	assert.NotContains(t, tr, "repos")
}
