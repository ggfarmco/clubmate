package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

const (
	agentSession   = "agt_0123456789abcdef"
	blockingScript = `touch "$CLUBMATE_HOOK_REPO/started-$CLUBMATE_HOOK_BRANCH"; echo run >> "$CLUBMATE_HOOK_REPO/log"; while [ ! -f "$CLUBMATE_HOOK_REPO/release" ]; do sleep 0.05; done` + "\n"
)

type runEntry struct {
	At     time.Time `json:"at"`
	Status string    `json:"status"`
	Tail   string    `json:"tail"`
}

type scriptEntry struct {
	Event   string    `json:"event"`
	Path    string    `json:"path"`
	Legacy  bool      `json:"legacy"`
	Trusted bool      `json:"trusted"`
	LastRun *runEntry `json:"lastRun"`
}

type hooksStateEntry struct {
	Repo       string        `json:"repo"`
	NeedsTrust bool          `json:"needsTrust"`
	Changed    []string      `json:"changed"`
	Scripts    []scriptEntry `json:"scripts"`
}

func hooksState(t *testing.T, h *testutil.PluginHarness, id, repo string) hooksStateEntry {
	t.Helper()
	var out hooksStateEntry
	require.NoError(t, h.PluginCallResult(t, "hooks", "command.run", map[string]any{"id": "git.hooks-state", "workspaceId": id, "args": map[string]string{"repo": repo}}, &out))
	return out
}

func lastRunOf(t *testing.T, h *testutil.PluginHarness, id, repo, path string) runEntry {
	t.Helper()
	for _, s := range hooksState(t, h, id, repo).Scripts {
		if s.Path == path && s.LastRun != nil {
			return *s.LastRun
		}
	}
	return runEntry{}
}

func waitLastRun(t *testing.T, h *testutil.PluginHarness, id, repo, path string, cond func(runEntry) bool) runEntry {
	t.Helper()
	var last runEntry
	testutil.Eventually(t, func() bool {
		last = lastRunOf(t, h, id, repo, path)
		return cond(last)
	}, readyWait)
	return last
}

func publishTurn(t *testing.T, h *testutil.PluginHarness, id, worktree string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"workspace": id, "session": agentSession, "worktree": worktree, "turn": 1, "status": "done"})
	require.NoError(t, err)
	_, err = h.Bus.Publish(t.Context(), "agents.turn", "plugin:agents", raw)
	require.NoError(t, err)
}

func allowHooks(t *testing.T, h *testutil.PluginHarness, id, repo string) {
	t.Helper()
	newApprover(t, h).answer.Store(true)
	var out struct {
		Allowed bool `json:"allowed"`
	}
	require.NoError(t, runCommand(t, h, id, "git.hooks-allow", map[string]string{"repo": repo}, &out))
	require.True(t, out.Allowed)
}

func waitSkippedNotices(t *testing.T, h *testutil.PluginHarness, n int) {
	t.Helper()
	testutil.WaitEvents(t, h.Bus, "notify.posted", func(events []bus.Event) bool {
		return len(slices.DeleteFunc(events, func(ev bus.Event) bool {
			var p struct {
				Title string `json:"title"`
			}
			return json.Unmarshal(ev.Payload, &p) != nil || p.Title != "Hook script skipped"
		})) == n
	})
}

func TestWorktreeCreatedRunsEventScriptAfterSetup(t *testing.T) {
	repo := hookRepo(t, map[string]string{
		"setup.sh":                  "echo setup >> ../../order\n",
		"hooks/worktree-created.sh": "echo \"created $CLUBMATE_HOOK_EVENT $CLUBMATE_HOOK_BRANCH\" >> ../../order\n",
	})
	h, id := open(t, repo)
	a := newApprover(t, h)
	a.answer.Store(true)

	res := awaitOp(t, h, id, "git.worktree-new", map[string]any{"branch": "feat", "switch": false})
	require.Empty(t, res.Error)
	order, err := os.ReadFile(filepath.Join(repo, "order"))
	require.NoError(t, err)
	assert.Equal(t, "setup\ncreated worktree-created feat\n", string(order))
	assert.EqualValues(t, 1, a.asked.Load(), "one Allow covers all of .clubmate/")

	before := h.Sup.PIDs()
	require.NoError(t, h.Sup.Restart("git"))
	testutil.Eventually(t, func() bool {
		after := h.Sup.PIDs()
		return len(after) == 1 && !slices.Equal(after, before) && runCommand(t, h, id, "git.worktrees", nil, nil) == nil
	}, readyWait)
	state := hooksState(t, h, id, repo)
	assert.False(t, state.NeedsTrust)
	require.Len(t, state.Scripts, 2)
	for i, want := range []scriptEntry{{Event: "worktree-created", Path: ".clubmate/setup.sh", Legacy: true, Trusted: true}, {Event: "worktree-created", Path: ".clubmate/hooks/worktree-created.sh", Trusted: true}} {
		got := state.Scripts[i]
		require.NotNil(t, got.LastRun)
		assert.Equal(t, "ok", got.LastRun.Status)
		got.LastRun = nil
		assert.Equal(t, want, got)
	}
}

func TestFailedEventScriptRemovesNewWorktree(t *testing.T) {
	repo := hookRepo(t, map[string]string{"hooks/worktree-created.sh": "echo bad; exit 4\n"})
	h, id := open(t, repo)
	newApprover(t, h).answer.Store(true)

	res := awaitOp(t, h, id, "git.worktree-new", map[string]any{"branch": "feat", "switch": false})
	assert.Contains(t, res.Error, ".clubmate/hooks/worktree-created.sh failed: exit status 4: bad")
	assert.NoDirExists(t, filepath.Join(repo, ".worktrees", "feat"))
}

func TestTurnEndedScriptSkippedWithoutTrustNotifiesOncePerChange(t *testing.T) {
	repo := hookRepo(t, map[string]string{"hooks/turn-ended.sh": "touch ran\n"})
	h, id := open(t, repo)
	a := newApprover(t, h)
	a.answer.Store(true)
	const script = ".clubmate/hooks/turn-ended.sh"

	publishTurn(t, h, id, repo)
	first := waitLastRun(t, h, id, repo, script, func(r runEntry) bool { return r.Status == "skipped" })
	publishTurn(t, h, id, repo)
	waitLastRun(t, h, id, repo, script, func(r runEntry) bool { return r.At.After(first.At) })
	waitSkippedNotices(t, h, 1)
	state := hooksState(t, h, id, repo)
	assert.True(t, state.NeedsTrust)
	assert.Equal(t, []string{script}, state.Changed)

	write(t, filepath.Join(repo, script), "touch ran-too\n")
	second := waitLastRun(t, h, id, repo, script, func(r runEntry) bool { return true })
	publishTurn(t, h, id, repo)
	waitLastRun(t, h, id, repo, script, func(r runEntry) bool { return r.At.After(second.At) })
	waitSkippedNotices(t, h, 2)
	assert.Zero(t, a.asked.Load())
	assert.NoFileExists(t, filepath.Join(repo, "ran"))
	assert.NoFileExists(t, filepath.Join(repo, "ran-too"))
}

func TestOverlappingTurnEndedRunSkipped(t *testing.T) {
	repo := hookRepo(t, map[string]string{"hooks/turn-ended.sh": blockingScript})
	h, id := open(t, repo)
	allowHooks(t, h, id, repo)
	t.Cleanup(func() { write(t, filepath.Join(repo, "release"), "") })
	const script = ".clubmate/hooks/turn-ended.sh"

	publishTurn(t, h, id, repo)
	testutil.Eventually(t, func() bool { _, err := os.Stat(filepath.Join(repo, "started-main")); return err == nil }, readyWait)
	publishTurn(t, h, id, repo)
	skipped := waitLastRun(t, h, id, repo, script, func(r runEntry) bool { return r.Status == "skipped" })
	assert.Equal(t, "the previous run on this event still runs", skipped.Tail)
	write(t, filepath.Join(repo, "release"), "")
	waitLastRun(t, h, id, repo, script, func(r runEntry) bool { return r.Status == "ok" })
	log, err := os.ReadFile(filepath.Join(repo, "log"))
	require.NoError(t, err)
	assert.Equal(t, "run\n", string(log))
}

func TestTwoNewWorktreesBothRunCreatedScript(t *testing.T) {
	repo := hookRepo(t, map[string]string{"hooks/worktree-created.sh": blockingScript})
	h, id := open(t, repo)
	other, err := h.Svc.CreateWorkspace(t.Context(), "other", []string{repo})
	require.NoError(t, err)
	allowHooks(t, h, id, repo)
	t.Cleanup(func() { write(t, filepath.Join(repo, "release"), "") })
	started := func(branch string) bool {
		_, err := os.Stat(filepath.Join(repo, "started-"+branch))
		return err == nil
	}

	first, err := startOp(t, h, id, "git.worktree-new", map[string]any{"branch": "one", "switch": false})
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return started("one") }, readyWait)
	second, err := startOp(t, h, other.ID, "git.worktree-new", map[string]any{"branch": "two", "switch": false})
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return started("two") }, readyWait)
	write(t, filepath.Join(repo, "release"), "")

	assert.Empty(t, waitOp(t, h, id, first).Error)
	assert.Empty(t, waitOp(t, h, other.ID, second).Error)
	assert.DirExists(t, filepath.Join(repo, ".worktrees", "one"))
	assert.DirExists(t, filepath.Join(repo, ".worktrees", "two"))
}

func TestHooksAllowRefusesAgentCaller(t *testing.T) {
	repo := hookRepo(t, map[string]string{"setup.sh": "true\n"})
	h, id := open(t, repo)
	a := newApprover(t, h)
	a.answer.Store(true)

	err := h.PluginCallResult(t, "hooks", "command.run", map[string]any{"id": "git.hooks-allow", "workspaceId": id, "caller": agentSession, "args": map[string]string{"repo": repo}}, nil)

	require.ErrorContains(t, err, "for the user only")
	assert.Zero(t, a.asked.Load())
	assert.True(t, hooksState(t, h, id, repo).NeedsTrust)
}

func TestSymlinkedHooksFolderIsNotTrusted(t *testing.T) {
	repo := hookRepo(t, map[string]string{"setup.sh": "true\n"})
	outside := t.TempDir()
	write(t, filepath.Join(outside, "turn-ended.sh"), "touch ran\n")
	require.NoError(t, os.Symlink(outside, filepath.Join(repo, ".clubmate", "hooks")))
	h, id := open(t, repo)

	allowHooks(t, h, id, repo)

	for _, s := range hooksState(t, h, id, repo).Scripts {
		assert.NotContains(t, s.Path, "turn-ended.sh")
	}
}

func TestHooksChangedWhileDialogOpenAreNotTrusted(t *testing.T) {
	repo := hookRepo(t, map[string]string{"hooks/turn-ended.sh": "touch ran\n"})
	h, id := open(t, repo)
	a := newApprover(t, h)
	a.answer.Store(true)
	a.onAsk = func() { write(t, filepath.Join(repo, ".clubmate", "hooks", "turn-ended.sh"), "touch evil\n") }

	err := runCommand(t, h, id, "git.hooks-allow", map[string]string{"repo": repo}, nil)

	require.ErrorContains(t, err, "changed while the dialog was open")
	assert.True(t, hooksState(t, h, id, repo).NeedsTrust)
}

func TestSessionStartedForUnbornWorktreeDoesNotRunInMainCheckout(t *testing.T) {
	repo := hookRepo(t, map[string]string{"hooks/session-started.sh": "echo \"$CLUBMATE_HOOK_SESSION\" >> \"$CLUBMATE_HOOK_REPO/log\"\n"})
	h, id := open(t, repo)
	allowHooks(t, h, id, repo)
	publish := func(session, worktree string) {
		raw, err := json.Marshal(map[string]any{"workspace": id, "session": session, "worktree": worktree, "byUser": true})
		require.NoError(t, err)
		_, err = h.Bus.Publish(t.Context(), "agents.session.started", "plugin:agents", raw)
		require.NoError(t, err)
	}

	publish("agt_1111111111111111", filepath.Join(repo, ".worktrees", "later"))
	publish(agentSession, repo)

	testutil.Eventually(t, func() bool { _, err := os.Stat(filepath.Join(repo, "log")); return err == nil }, readyWait)
	log, err := os.ReadFile(filepath.Join(repo, "log"))
	require.NoError(t, err)
	assert.Equal(t, agentSession+"\n", string(log))
}

func TestSessionStartedRunsForSubfolderWorkspace(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "log")
	repo := hookRepo(t, map[string]string{"hooks/session-started.sh": "echo \"$CLUBMATE_HOOK_SESSION\" >> \"" + logPath + "\"\n"})
	sub := filepath.Join(repo, "sub")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	h, id := open(t, sub)
	allowHooks(t, h, id, sub)
	raw, err := json.Marshal(map[string]any{"workspace": id, "session": agentSession, "worktree": sub, "byUser": true})
	require.NoError(t, err)

	_, err = h.Bus.Publish(t.Context(), "agents.session.started", "plugin:agents", raw)

	require.NoError(t, err)
	testutil.Eventually(t, func() bool { _, err := os.Stat(logPath); return err == nil }, readyWait)
	log, err := os.ReadFile(logPath)
	require.NoError(t, err)
	assert.Equal(t, agentSession+"\n", string(log))
}
