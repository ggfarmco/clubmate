package main_test

import (
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

const (
	editorManifest     = `{"id":"editor-nvim","name":"Code","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"editor-nvim","title":"Code","order":10}],"commands":[{"id":"editor-nvim.checktime","title":"Checktime","hidden":true,"handles":["git.worktree.switched"]},{"id":"editor-nvim.guard-switch","title":"Guard Switch","hidden":true,"handles":["git.worktree.switching"]}]}}`
	readyWait          = 15 * time.Second
	maxParallel        = 6
	stopEditorManifest = `{"id":"editor-nvim","name":"Code","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"editor-nvim.stop-root","title":"Stop Root","hidden":true,"handles":["git.worktree.removing"]},{"id":"editor-nvim.release-root","title":"Release Root","hidden":true,"handles":["git.worktree.released"]}]},"echoResults":{"editor-nvim.stop-root":{},"editor-nvim.release-root":{}}}`
	agentsManifest     = `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"agents.stop-root","title":"Stop Worktree Agents","hidden":true,"handles":["git.worktree.vacating"]}]},"echoResults":{"agents.stop-root":{}}}`
)

func TestMain(m *testing.M) {
	os.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("SHELL", "/bin/sh")
	flag.Parse()
	limited := false
	flag.Visit(func(f *flag.Flag) { limited = limited || f.Name == "test.parallel" })
	if !limited {
		flag.Set("test.parallel", strconv.Itoa(min(maxParallel, runtime.GOMAXPROCS(0))))
	}
	os.Exit(m.Run())
}

func git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T, files ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "config", "user.name", "t")
	git(t, repo, "config", "user.email", "t@t")
	for _, f := range files {
		write(t, filepath.Join(repo, f), "one\n")
	}
	return repo
}

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func open(t *testing.T, repo string, dirs ...string) (*testutil.PluginHarness, string) {
	t.Helper()
	h := testutil.NewHarness(t)
	h.Start(t, append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json")}, dirs...)...)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	waitReady(t, h)
	return h, p.ID
}

func waitReady(t *testing.T, h *testutil.PluginHarness) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		events, err := h.Bus.Read(t.Context(), "git.ready", 0, 1)
		_, running := h.Sup.Conn("git")
		return err == nil && len(events) > 0 && running
	}, readyWait)
}

func commandArgs(t *testing.T, h *testutil.PluginHarness, command string, n int) []json.RawMessage {
	t.Helper()
	var out []json.RawMessage
	testutil.WaitEvents(t, h.Bus, "echo.command", func(events []bus.Event) bool {
		out = nil
		for _, ev := range events {
			var call struct {
				ID   string          `json:"id"`
				Args json.RawMessage `json:"args"`
			}
			require.NoError(t, json.Unmarshal(ev.Payload, &call))
			if call.ID == command {
				out = append(out, call.Args)
			}
		}
		return len(out) >= n
	})
	return out
}

type opResult struct {
	Done   bool   `json:"done"`
	Error  string `json:"error"`
	Path   string `json:"path"`
	Notice string `json:"notice"`
	Note   string `json:"note"`
}

type outcomeEntry struct {
	Workspace string       `json:"workspace"`
	ID        string       `json:"id"`
	Message   string       `json:"message"`
	Confirm   *promptEntry `json:"confirm"`
}

type promptEntry struct {
	Title   string          `json:"title"`
	Detail  string          `json:"detail"`
	Command string          `json:"command"`
	Args    json.RawMessage `json:"args"`
}

func committedRepo(t *testing.T) string {
	t.Helper()
	repo := newRepo(t, "a.go")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "init")
	return repo
}

func runCommand(t *testing.T, h *testutil.PluginHarness, id, command string, args, out any) error {
	t.Helper()
	return h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": id, "args": args}, out)
}

func firstRoot(t *testing.T, h *testutil.PluginHarness, id string) string {
	t.Helper()
	p, err := h.Svc.GetWorkspace(t.Context(), id)
	require.NoError(t, err)
	return p.Folders[0].Root()
}

func waitOp(t *testing.T, h *testutil.PluginHarness, id, op string) opResult {
	t.Helper()
	var res opResult
	require.True(t, testutil.Poll(func() bool {
		res = opResult{}
		require.NoError(t, runCommand(t, h, id, "git.worktree-op-status", map[string]string{"id": op}, &res))
		return res.Done
	}, 150*time.Second), "operation %s did not finish", op)
	return res
}

func outcomesUntil(t *testing.T, h *testutil.PluginHarness, done func([]outcomeEntry) bool) []outcomeEntry {
	t.Helper()
	var out []outcomeEntry
	testutil.WaitEvents(t, h.Bus, "git.outcome", func(events []bus.Event) bool {
		out = make([]outcomeEntry, 0, len(events))
		for _, ev := range events {
			var o outcomeEntry
			require.NoError(t, json.Unmarshal(ev.Payload, &o))
			out = append(out, o)
		}
		return done(out)
	})
	return out
}

func outcomes(t *testing.T, h *testutil.PluginHarness, n int) []outcomeEntry {
	t.Helper()
	return outcomesUntil(t, h, func(o []outcomeEntry) bool { return len(o) >= n })
}

func agentsRemove(t *testing.T, h *testutil.PluginHarness, id string, args map[string]any) opResult {
	t.Helper()
	var op struct {
		ID string `json:"id"`
	}
	require.NoError(t, h.PluginCallResult(t, "agents", "command.run", map[string]any{"id": "git.worktree-remove", "workspaceId": id, "args": args}, &op))
	return waitOp(t, h, id, op.ID)
}

func TestWorktreeRemoveKeepsAWorktreeThatCostsMoreThanSeen(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), "*.log\n.env\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "ignore")
	dirty := branchTree(t, repo, "dirty", 0, false)
	write(t, filepath.Join(dirty, "x.go"), "one\n")
	write(t, filepath.Join(dirty, "y.go"), "one\n")
	ignored := branchTree(t, repo, "ignored", 0, false)
	write(t, filepath.Join(ignored, "a.log"), "one\n")
	write(t, filepath.Join(ignored, ".env"), "one\n")
	detached := branchTree(t, repo, "detached", 0, false)
	git(t, detached, "checkout", "-q", "--detach")
	write(t, filepath.Join(detached, "x.go"), "one\n")
	git(t, detached, "add", ".")
	git(t, detached, "commit", "-qm", "loose")
	h, id := open(t, repo)

	var states []struct{ Changes string }
	require.NoError(t, h.PluginCallResult(t, "agents", "command.run", map[string]any{
		"id": "git.worktree-state", "workspaceId": id, "args": map[string]any{"paths": []string{dirty}},
	}, &states))
	require.Len(t, states, 1)
	require.NotEmpty(t, states[0].Changes)
	write(t, filepath.Join(dirty, "x.go"), "two\n")
	for _, args := range []map[string]any{
		{"path": dirty, "discard": true, "seenDirty": 2, "seenChanges": states[0].Changes},
		{"path": dirty, "discard": true, "seenDirty": 1},
		{"path": dirty, "discard": true},
		{"path": ignored, "left": true, "repo": repo},
		{"path": detached, "left": true, "repo": repo},
	} {
		assert.Equal(t, "it has more to lose than when you looked", agentsRemove(t, h, id, args).Error, args)
	}
	assert.FileExists(t, filepath.Join(dirty, "y.go"))
	assert.FileExists(t, filepath.Join(ignored, ".env"))
	assert.DirExists(t, detached)

	assert.Empty(t, agentsRemove(t, h, id, map[string]any{"path": dirty, "discard": true, "seenDirty": 2}).Error)
	assert.Empty(t, agentsRemove(t, h, id, map[string]any{"path": ignored, "left": true, "repo": repo, "seenSecrets": 1}).Error)
	assert.Empty(t, agentsRemove(t, h, id, map[string]any{"path": detached, "left": true, "repo": repo, "seenOrphans": 1}).Error)
	assert.NoDirExists(t, dirty)
	assert.NoDirExists(t, ignored)
	assert.NoDirExists(t, detached)
}

func TestWorktreeSwitchNeverRepointsTheWorkspace(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	feat := filepath.Join(repo, ".worktrees", "feat")
	git(t, repo, "worktree", "add", "-q", "-b", "feature", feat)
	h, id := open(t, repo)
	require.Error(t, runCommand(t, h, id, "git.worktree-switch", map[string]string{"path": feat}, nil)) // this harness has no editor
	require.Equal(t, repo, firstRoot(t, h, id))
	p, err := h.Svc.GetWorkspace(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, []string{repo}, p.Paths())
}

func TestABranchThatIsOnlyOnOriginIsNotMadeWithBaseNone(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	origin := t.TempDir()
	git(t, origin, "init", "-q", "--bare")
	git(t, repo, "remote", "add", "origin", origin)
	git(t, repo, "push", "-q", "origin", "HEAD:refs/heads/release")
	git(t, repo, "fetch", "-q", "origin")
	git(t, repo, "branch", "local")
	h, id := open(t, repo)
	worktree := func(branch string) opResult {
		var op struct {
			ID string `json:"id"`
		}
		require.NoError(t, runCommand(t, h, id, "git.worktree-new", map[string]any{"branch": branch, "base": "none", "switch": false}, &op))
		return waitOp(t, h, id, op.ID)
	}
	assert.Equal(t, "there is no local branch 'release'", worktree("release").Error)
	assert.Empty(t, git(t, repo, "branch", "--list", "release"))
	assert.Empty(t, worktree("local").Error)
}
