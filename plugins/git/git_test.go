package main_test

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	"clubmate/internal/session"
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
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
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

type sessionEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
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

func startOp(t *testing.T, h *testutil.PluginHarness, id, command string, args any) (string, error) {
	t.Helper()
	var started struct {
		ID string `json:"id"`
	}
	err := runCommand(t, h, id, command, args, &started)
	return started.ID, err
}

func awaitOp(t *testing.T, h *testutil.PluginHarness, id, command string, args any) opResult {
	t.Helper()
	op, err := startOp(t, h, id, command, args)
	require.NoError(t, err)
	return waitOp(t, h, id, op)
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

func outcomeOf(t *testing.T, h *testutil.PluginHarness, op string) outcomeEntry {
	t.Helper()
	byOp := func(o outcomeEntry) bool { return o.ID == op }
	got := outcomesUntil(t, h, func(o []outcomeEntry) bool { return slices.ContainsFunc(o, byOp) })
	return got[slices.IndexFunc(got, byOp)]
}

func TestNewWorktreeRefusesSymlink(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Symlink(outside, filepath.Join(repo, ".worktrees")))
	h, id := open(t, repo)

	_, err = startOp(t, h, id, "git.worktree-new", map[string]string{"branch": "evil"})
	assert.ErrorContains(t, err, "worktrees folder must not be a symlink")
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries)
	assert.Equal(t, repo, firstRoot(t, h, id))
}

func TestRemoveWorktreeRefusals(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	feat := filepath.Join(repo, ".worktrees", "feat")
	git(t, repo, "worktree", "add", "-q", "-b", "feat", feat)
	dirty := filepath.Join(repo, ".worktrees", "dirty")
	git(t, repo, "worktree", "add", "-q", "-b", "dirty", dirty)
	write(t, filepath.Join(dirty, "new.go"), "n\n")
	h, id := open(t, repo, testutil.EchoPluginDirAs(t, stopEditorManifest))
	shell := func(owner string) sessionEntry {
		s, err := h.Svc.CreateSession(t.Context(), session.CreateRequest{WorkspaceID: id, Title: owner, Owner: owner, Command: []string{"sh", "-c", "exec cat"}, Cwd: feat})
		require.NoError(t, err)
		return sessionEntry{ID: s.ID, Title: s.Title}
	}
	terminal, editor := shell("terminals"), shell("editor-nvim")

	var users []sessionEntry
	require.NoError(t, runCommand(t, h, id, "git.worktree-sessions", map[string]string{"path": feat}, &users))
	assert.Contains(t, users, terminal)
	assert.NotContains(t, users, editor)
	var prompt promptEntry
	require.NoError(t, runCommand(t, h, id, "git.worktree-remove-prompt", map[string]string{"path": feat}, &prompt))
	assert.Equal(t, "Remove worktree feat? Its branch is kept.", prompt.Title)
	assert.Equal(t, "Terminals still in it: terminals", prompt.Detail)
	assert.Equal(t, "git.worktree-remove", prompt.Command)
	assert.JSONEq(t, fmt.Sprintf(`{"repo":%q,"path":%q}`, repo, feat), string(prompt.Args))

	assert.ErrorContains(t, runCommand(t, h, id, "git.worktree-remove-prompt", map[string]string{"path": repo}, nil), "cannot remove the main checkout")
	_, err := startOp(t, h, id, "git.worktree-remove", map[string]string{"path": repo})
	assert.ErrorContains(t, err, "cannot remove the main checkout")
	assert.Equal(t, "worktree has uncommitted changes", awaitOp(t, h, id, "git.worktree-remove", map[string]string{"path": dirty}).Error)
	assert.ErrorContains(t, runCommand(t, h, id, "git.worktree-remove", map[string]any{"path": dirty, "discard": true}, nil), "only the app discards")
	assert.DirExists(t, dirty)

	p, err := h.Svc.CreateWorkspace(t.Context(), "feat", []string{feat})
	require.NoError(t, err)
	_, err = startOp(t, h, p.ID, "git.worktree-remove", map[string]string{"path": feat})
	assert.ErrorContains(t, err, "cannot remove the checkout of the workspace folder")
	assert.DirExists(t, feat)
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

	for _, args := range []map[string]any{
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

func TestPlainWorktreeRemoveKeepsSecretsAndOrphansUntilTheAppAsks(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), ".env\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "ignore")
	write(t, filepath.Join(repo, ".env"), "shared\n")
	copied := branchTree(t, repo, "copied", 0, false)
	write(t, filepath.Join(copied, ".env"), "shared\n")
	own := branchTree(t, repo, "own", 0, false)
	write(t, filepath.Join(own, ".env"), "own\n")
	detached := branchTree(t, repo, "detached", 0, false)
	git(t, detached, "checkout", "-q", "--detach")
	write(t, filepath.Join(detached, "x.go"), "one\n")
	git(t, detached, "add", ".")
	git(t, detached, "commit", "-qm", "loose")
	h, id := open(t, repo)

	assert.Equal(t, "removing it would lose ignored .env; remove it from the app, which asks first", awaitOp(t, h, id, "git.worktree-remove", map[string]string{"path": own}).Error)
	assert.Equal(t, "removing it would lose 1 commit on no branch; remove it from the app, which asks first", awaitOp(t, h, id, "git.worktree-remove", map[string]string{"path": detached}).Error)
	assert.FileExists(t, filepath.Join(own, ".env"))
	assert.DirExists(t, detached)

	var prompt promptEntry
	require.NoError(t, runCommand(t, h, id, "git.worktree-remove-prompt", map[string]string{"path": detached}, &prompt))
	assert.Equal(t, fmt.Sprintf("Remove detached worktree %s?", git(t, detached, "rev-parse", "--short", "HEAD")), prompt.Title)
	assert.Equal(t, "Loses 1 commit on no branch.", prompt.Detail)
	assert.ErrorContains(t, h.PluginCallResult(t, "agents", "command.run", map[string]any{"id": "git.worktree-remove", "workspaceId": id, "args": prompt.Args}, nil), "only the app removes")
	assert.Equal(t, opResult{Done: true}, awaitOp(t, h, id, "git.worktree-remove", prompt.Args))
	assert.Equal(t, opResult{Done: true}, awaitOp(t, h, id, "git.worktree-remove", map[string]string{"path": copied}))
	assert.NoDirExists(t, detached)
	assert.NoDirExists(t, copied)
}

func TestLeftAloneIsRefusedToEveryoneButAgents(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	tree := branchTree(t, repo, "pay", 0, false)
	outside := committedRepo(t)
	h, id := open(t, repo)

	for _, command := range []string{"git.worktree-remove", "git.worktree-remove-prompt"} {
		for _, args := range []map[string]any{
			{"repo": repo, "path": tree, "left": true},
			{"repo": outside, "path": filepath.Join(outside, "x"), "left": true},
		} {
			assert.ErrorContains(t, runCommand(t, h, id, command, args, nil), "only the app", command)
		}
	}
	assert.DirExists(t, tree)
}

func TestWorktreeRemoveKeepsAWorktreeWithSubmodules(t *testing.T) {
	t.Parallel()
	repo, dir := submoduleTree(t)
	write(t, filepath.Join(dir, "lib", "untracked.go"), "one\n")
	write(t, filepath.Join(dir, "top.go"), "one\n")
	h, id := open(t, repo)

	res := agentsRemove(t, h, id, map[string]any{"path": dir, "discard": true, "seenDirty": 1})

	assert.Equal(t, "it holds submodules or repos Clubmate can't read", res.Error)
	assert.FileExists(t, filepath.Join(dir, "lib", "untracked.go"))
}

func TestRemovedWorktreeFallsBack(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	feat := filepath.Join(repo, ".worktrees", "feat")
	git(t, repo, "worktree", "add", "-q", "-b", "feature", feat)
	h, id := open(t, repo)
	require.NoError(t, runCommand(t, h, id, "git.worktree-switch", map[string]string{"path": feat}, nil))
	require.Equal(t, feat, firstRoot(t, h, id))

	require.NoError(t, os.RemoveAll(feat))

	assert.Equal(t, []outcomeEntry{{Workspace: id, Message: "Worktree feature no longer exists — back on main"}}, outcomes(t, h, 1))
	p, err := h.Svc.GetWorkspace(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, []string{repo}, p.Paths())
	assert.Empty(t, p.Folders[0].Worktree)
}

func TestInPlaceSwitchPublishesChanged(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	h, id := open(t, repo)
	sub, err := h.Bus.Subscribe("git.changed", math.MaxInt64)
	require.NoError(t, err)
	t.Cleanup(sub.Close)

	var ev bus.Event
	n := 0
	testutil.Repeat(t, func() {
		git(t, repo, "switch", "-q", "-c", fmt.Sprintf("b%d", n))
		n++
	}, func() bool {
		select {
		case ev = <-sub.C():
			return true
		default:
			return false
		}
	}, 15*time.Second)

	var payload struct {
		Workspace string `json:"workspace"`
	}
	require.NoError(t, json.Unmarshal(ev.Payload, &payload))
	assert.Equal(t, id, payload.Workspace)
}

func TestSwitchRefusedWhileBusy(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	feat := filepath.Join(repo, ".worktrees", "feat")
	git(t, repo, "worktree", "add", "-q", "-b", "feat", feat)
	hook := filepath.Join(repo, ".git", "hooks", "post-checkout")
	require.NoError(t, os.MkdirAll(filepath.Dir(hook), 0o700))
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\nsleep 2\n"), 0o700))
	h, id := open(t, repo)
	op, err := startOp(t, h, id, "git.worktree-new", map[string]any{"branch": "slow", "switch": false})
	require.NoError(t, err)

	err = runCommand(t, h, id, "git.worktree-switch", map[string]string{"path": feat}, nil)
	assert.ErrorContains(t, err, "another git operation is running")
	assert.Equal(t, repo, firstRoot(t, h, id))
	assert.Empty(t, waitOp(t, h, id, op).Error)
}

func commitAt(t *testing.T, repo, file, date string) {
	t.Helper()
	write(t, filepath.Join(repo, file), date+"\n")
	git(t, repo, "add", ".")
	cmd := exec.Command("git", "-C", repo, "commit", "-qm", file, "--date", date)
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+date)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func clonedRepo(t *testing.T) string {
	t.Helper()
	origin := committedRepo(t)
	git(t, origin, "checkout", "-qb", "remote-only")
	commitAt(t, origin, "r.go", "2022-01-01T00:00:00Z")
	git(t, origin, "checkout", "-q", "main")
	clone, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git(t, clone, "clone", "-q", origin, ".")
	git(t, clone, "config", "user.name", "t")
	git(t, clone, "config", "user.email", "t@t")
	return clone
}

func TestBranchSwitchRefusesAnAgentSessionCaller(t *testing.T) {
	t.Parallel()
	repo := clonedRepo(t)
	git(t, repo, "worktree", "add", "-q", "-b", "wt", filepath.Join(repo, ".worktrees", "wt"))
	h, id := open(t, repo, switchEditor(t, ""))

	err := h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "git.branch-switch", "workspaceId": id, "caller": "agt_0123456789abcdef", "args": map[string]string{"branch": "wt"}}, nil)

	require.ErrorContains(t, err, "for the user only")
	testutil.Never(t, func() bool { return firstRoot(t, h, id) != repo }, testutil.Timeout(300*time.Millisecond))
}

func switchEditor(t *testing.T, refusal string) string {
	t.Helper()
	canned := `"echoResults":{"editor-nvim.guard-switch":null,"editor-nvim.checktime":null},`
	if refusal != "" {
		canned += fmt.Sprintf(`"echoErrors":{"editor-nvim.guard-switch":%q},`, refusal)
	}
	return testutil.EchoPluginDirAs(t, strings.Replace(editorManifest, `{"id":"editor-nvim",`, `{"id":"editor-nvim",`+canned, 1))
}

func TestBranchSwitchRefusesUnsavedBuffers(t *testing.T) {
	t.Parallel()
	repo := clonedRepo(t)
	h, id := open(t, repo, switchEditor(t, "Save or discard unsaved changes first: a.go"))

	_, err := startOp(t, h, id, "git.branch-switch", map[string]string{"branch": "origin/remote-only"})
	assert.ErrorContains(t, err, "Save or discard unsaved changes first: a.go")
	assert.Equal(t, "main", git(t, repo, "branch", "--show-current"))
}

type approver struct {
	asked  atomic.Int32
	answer atomic.Bool
	last   atomic.Pointer[confirmRequest]
	onAsk  func()
}

type confirmRequest struct {
	Title  string            `json:"title"`
	Args   map[string]string `json:"args"`
	Body   string            `json:"body"`
	Plugin bool              `json:"plugin"`
}

func newApprover(t *testing.T, h *testutil.PluginHarness) *approver {
	t.Helper()
	serverSide, clientSide := net.Pipe()
	server := h.Srv.ServeConn(context.Background(), jsonrpc2.NewPlainObjectStream(serverSide), rpc.Caller{})
	a := &approver{}
	handler := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		if req.Method != "ui.confirm" {
			return nil, nil
		}
		var p confirmRequest
		if err := json.Unmarshal(*req.Params, &p); err != nil {
			return nil, err
		}
		a.last.Store(&p)
		a.asked.Add(1)
		if a.onAsk != nil {
			a.onAsk()
		}
		return map[string]bool{"approved": a.answer.Load()}, nil
	})
	conn := jsonrpc2.NewConn(context.Background(), jsonrpc2.NewPlainObjectStream(clientSide), jsonrpc2.AsyncHandler(handler))
	t.Cleanup(func() {
		conn.Close()
		server.Close()
	})
	require.NoError(t, conn.Call(t.Context(), "client.register", map[string]any{"handles": []string{"ui.confirm"}}, nil))
	return a
}

func hookRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := committedRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".clubmate"), 0o755))
	for name, content := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(repo, ".clubmate", name)), 0o755))
		write(t, filepath.Join(repo, ".clubmate", name), content)
	}
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "hooks")
	return repo
}

func TestWorktreeHooksTooLargeAreSkippedUnasked(t *testing.T) {
	t.Parallel()
	repo := hookRepo(t, map[string]string{"setup.sh": "touch setup-ran\n", "blob": strings.Repeat("x", 64<<10)})
	h, id := open(t, repo)
	a := newApprover(t, h)

	res := awaitOp(t, h, id, "git.worktree-new", map[string]any{"branch": "feat", "switch": false})
	assert.Equal(t, "Skipped .clubmate/setup.sh: .clubmate/ holds more than 64 KiB to review", res.Notice)
	assert.NoFileExists(t, filepath.Join(repo, ".worktrees", "feat", "setup-ran"))
	assert.Zero(t, a.asked.Load())
}

func TestWorktreeSetupFailureRemovesWorktree(t *testing.T) {
	t.Parallel()
	repo := hookRepo(t, map[string]string{"setup.sh": "echo boom; exit 3\n"})
	h, id := open(t, repo)
	newApprover(t, h).answer.Store(true)

	res := awaitOp(t, h, id, "git.worktree-new", map[string]any{"branch": "feat", "switch": false})
	assert.Contains(t, res.Error, ".clubmate/setup.sh failed: exit status 3: boom")
	assert.NoDirExists(t, filepath.Join(repo, ".worktrees", "feat"))
	git(t, repo, "rev-parse", "--verify", "-q", "feat")
}

func TestWorktreeRemoveRefusalStopsBeforeVacating(t *testing.T) {
	t.Parallel()
	repo := committedRepo(t)
	feat := filepath.Join(repo, ".worktrees", "feat")
	git(t, repo, "worktree", "add", "-q", "-b", "feature", feat)
	editor := strings.Replace(stopEditorManifest, `"echoResults"`, `"echoErrors":{"editor-nvim.stop-root":"unsaved buffers: a.go"},"echoResults"`, 1)
	h, id := open(t, repo, testutil.EchoPluginDirAs(t, editor, agentsManifest))
	testutil.Eventually(t, func() bool {
		return !slices.ContainsFunc(h.Sup.Statuses(), func(s plugin.Status) bool { return s.State != "running" })
	}, readyWait)

	op, err := startOp(t, h, id, "git.worktree-remove", map[string]string{"path": feat})
	require.NoError(t, err)
	assert.Equal(t, opResult{Done: true, Error: "unsaved buffers: a.go"}, waitOp(t, h, id, op))
	asked := outcomeOf(t, h, op)
	assert.Empty(t, asked.Message)
	require.NotNil(t, asked.Confirm)
	assert.Equal(t, "Worktree feature has unsaved buffers: a.go. Remove it and discard the changes?", asked.Confirm.Title)
	assert.Equal(t, "git.worktree-remove", asked.Confirm.Command)
	assert.JSONEq(t, fmt.Sprintf(`{"repo":%q,"path":%q,"force":true}`, repo, feat), string(asked.Confirm.Args))

	op, err = startOp(t, h, id, "git.worktree-remove", asked.Confirm.Args)
	require.NoError(t, err)
	assert.Equal(t, opResult{Done: true, Error: "unsaved buffers: a.go"}, waitOp(t, h, id, op))
	assert.Equal(t, outcomeEntry{Workspace: id, ID: op, Message: "unsaved buffers: a.go"}, outcomeOf(t, h, op))
	assert.DirExists(t, feat)
	assert.JSONEq(t, fmt.Sprintf(`{"path":%q,"root":%q,"force":true}`, feat, feat), string(commandArgs(t, h, "editor-nvim.stop-root", 2)[1]))
	assert.Len(t, commandArgs(t, h, "editor-nvim.release-root", 2), 2)
	testutil.Never(t, func() bool {
		return len(commandArgs(t, h, "agents.stop-root", 0)) > 0 || len(commandArgs(t, h, "editor-nvim.release-root", 0)) > 2
	}, 250*time.Millisecond)
}
