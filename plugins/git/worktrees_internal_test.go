package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func TestSwitchHoldsBusyGateWhileSettingWorktree(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	feat := filepath.Join(repo, ".worktrees", "feat")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"},
		{"worktree", "add", "-q", "-b", "feat", feat},
	} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	var s state
	busyDuringSet := make(chan bool, 1)
	h := fakeCore(t, func(req *jsonrpc2.Request) (any, error) {
		p := pluginsdk.Workspace{ID: "p", Folders: []pluginsdk.Folder{{Path: repo}}}
		if req.Method == "workspace.worktree.set" {
			busyDuringSet <- !s.claim()
		}
		return p, nil
	})

	require.NoError(t, switchWorktree(t.Context(), h, "p", &s, "", feat))
	assert.True(t, <-busyDuringSet)
	assert.True(t, s.claim())
}

func TestRemoteForDisplayDropsCredentials(t *testing.T) {
	tests := []struct{ name, url, want string }{
		{"https token", "https://ghp_secret@github.com/a/b.git", "https://github.com/a/b.git"},
		{"https password", "https://me:pw@github.com/a/b.git", "https://github.com/a/b.git"},
		{"scp form", "git@github.com:a/b.git", "git@github.com:a/b.git"},
		{"ssh keeps the login", "ssh://git@github.com/a/b.git", "ssh://git@github.com/a/b.git"},
		{"local path", "/srv/git/b.git", "/srv/git/b.git"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, remoteForDisplay(tt.url))
		})
	}
}

func fakeCore(t *testing.T, handle func(*jsonrpc2.Request) (any, error)) *pluginsdk.Host {
	t.Helper()
	coreSide, pluginSide := net.Pipe()
	handler := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		return handle(req)
	})
	conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), handler)
	t.Cleanup(func() { conn.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	init := func(_ context.Context, h *pluginsdk.Host) error {
		ready <- h
		return nil
	}
	go func() { _ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{Init: init}) }()
	require.NoError(t, conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": pluginsdk.ProtocolVersion, "pluginId": "git"}, nil))
	select {
	case h := <-ready:
		return h
	case <-time.After(testutil.Timeout(3 * time.Second)):
		t.Fatal("Init not called")
		return nil
	}
}

func branchRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitT(t, repo, "init", "-q", "-b", "main")
	gitT(t, repo, "config", "user.name", "t")
	gitT(t, repo, "config", "user.email", "t@t")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.go"), []byte("one\n"), 0o600))
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-qm", "one")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "b.go"), []byte("two\n"), 0o600))
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-qm", "two")
	gitT(t, repo, "checkout", "-q", "main")
	return repo
}

func gitT(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func TestDeleteBranchKeepsWhatGitWouldRefuse(t *testing.T) {
	t.Parallel()
	repo := branchRepo(t)
	tip := gitT(t, repo, "rev-parse", "feat")

	require.Error(t, deleteBranchIn(t.Context(), repo, "feat", tip))
	require.ErrorIs(t, deleteBranchIn(t.Context(), repo, "feat", "0000"), errBranchMoved)
	require.ErrorIs(t, deleteBranchIn(t.Context(), repo, "main", gitT(t, repo, "rev-parse", "main")), errDefaultBranch)

	assert.Equal(t, tip, gitT(t, repo, "rev-parse", "feat"))
}

func TestDeleteBranchKeepsABranchOnTheRemote(t *testing.T) {
	t.Parallel()
	repo := branchRepo(t)
	tip := gitT(t, repo, "rev-parse", "feat")
	gitT(t, repo, "merge", "-q", "feat")
	gitT(t, repo, "update-ref", "refs/remotes/origin/feat", tip)

	require.ErrorIs(t, deleteBranchIn(t.Context(), repo, "feat", tip), errBranchOnRemote)

	assert.Equal(t, tip, gitT(t, repo, "rev-parse", "refs/remotes/origin/feat"))
	assert.Equal(t, tip, gitT(t, repo, "rev-parse", "refs/heads/feat"))
}

func TestDeleteBranchTakesWhatLanded(t *testing.T) {
	t.Parallel()
	tests := map[string]func(t *testing.T, repo string){
		"merged": func(t *testing.T, repo string) { gitT(t, repo, "merge", "-q", "--no-ff", "-m", "m", "feat") },
		"squashed": func(t *testing.T, repo string) {
			gitT(t, repo, "merge", "-q", "--squash", "feat")
			gitT(t, repo, "commit", "-qm", "s")
		},
	}
	for name, land := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := branchRepo(t)
			tip := gitT(t, repo, "rev-parse", "feat")
			land(t, repo)
			hooks, marker := t.TempDir(), filepath.Join(t.TempDir(), "ran")
			hook := "#!/bin/sh\ntouch " + marker + "\n"
			require.NoError(t, os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte(hook), 0o755))
			gitT(t, repo, "config", "core.hooksPath", hooks)
			gitT(t, repo, "config", "branch.feat.remote", "origin")

			require.NoError(t, deleteBranchIn(t.Context(), repo, "feat", tip))

			assert.Empty(t, gitT(t, repo, "branch", "--list", "feat"))
			assert.NoFileExists(t, marker)
			assert.NotContains(t, gitT(t, repo, "config", "list", "--local", "--name-only"), "branch.feat.")
		})
	}
}

func TestDeleteBranchKeepsALandedBranchMovedOrInUse(t *testing.T) {
	t.Parallel()
	repo := branchRepo(t)
	tip := gitT(t, repo, "rev-parse", "feat")
	gitT(t, repo, "merge", "-q", "--squash", "feat")
	gitT(t, repo, "commit", "-qm", "s")

	require.ErrorIs(t, forceDeleteBranch(t.Context(), repo, "feat", gitT(t, repo, "rev-parse", "main")), errBranchMoved)
	gitT(t, repo, "worktree", "add", "-q", filepath.Join(t.TempDir(), "feat"), "feat")
	require.Error(t, deleteBranchIn(t.Context(), repo, "feat", tip))

	assert.Equal(t, tip, gitT(t, repo, "rev-parse", "feat"))
}

func TestDeleteBranchWithoutExactProofStays(t *testing.T) {
	t.Parallel()
	repo := branchRepo(t)
	tip := gitT(t, repo, "rev-parse", "feat")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "b.go"), []byte("tw o\n"), 0o600))
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-qm", "nearly the same")

	require.Error(t, deleteBranchIn(t.Context(), repo, "feat", tip))

	assert.Equal(t, tip, gitT(t, repo, "rev-parse", "feat"))
}

func TestDeleteBranchWithNoNetChangeStays(t *testing.T) {
	t.Parallel()
	repo := branchRepo(t)
	gitT(t, repo, "checkout", "-q", "feat")
	gitT(t, repo, "revert", "--no-edit", "HEAD")
	gitT(t, repo, "checkout", "-q", "main")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "later.go"), []byte("later\n"), 0o600))
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-qm", "later")
	tip := gitT(t, repo, "rev-parse", "feat")

	require.Error(t, deleteBranchIn(t.Context(), repo, "feat", tip))

	assert.Equal(t, tip, gitT(t, repo, "rev-parse", "feat"))
}

const lockShimTemplate = `#!/bin/sh
real_git="__REALGIT__"
mode="__MODE__"
flag="__FLAG__"
counter="__COUNTER__"
workdir=""
prev=""
is_reset=0
for a in "$@"; do
  if [ "$prev" = "-C" ]; then workdir="$a"; fi
  if [ "$a" = "reset" ]; then is_reset=1; fi
  prev="$a"
done
if [ "$is_reset" = "1" ]; then
  count=$(cat "$counter" 2>/dev/null)
  count=$(( ${count:-0} + 1 ))
  echo "$count" > "$counter"
  hold=1
  if [ "$mode" = "once" ] && [ -e "$flag" ]; then hold=0; fi
  if [ "$hold" = "1" ]; then
    touch "$flag" 2>/dev/null
    gitdir=$("$real_git" -C "$workdir" rev-parse --absolute-git-dir 2>/dev/null)
    if [ -n "$gitdir" ]; then touch "$gitdir/index.lock" 2>/dev/null; fi
  fi
fi
exec "$real_git" "$@"
`

func lockHoldingGitShim(t *testing.T, mode string) string {
	t.Helper()
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	flag := filepath.Join(t.TempDir(), "held")
	counter := filepath.Join(t.TempDir(), "count")
	script := strings.NewReplacer(
		"__REALGIT__", realGit,
		"__MODE__", mode,
		"__FLAG__", flag,
		"__COUNTER__", counter,
	).Replace(lockShimTemplate)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return counter
}

const lockHookTemplate = `#!/bin/sh
mode="__MODE__"
flag="__FLAG__"
counter="__COUNTER__"
cd_=$(git rev-parse --git-common-dir 2>/dev/null) || exit 0
case "$cd_" in /*) ;; *) cd_="$(pwd)/$cd_" ;; esac
for d in "$cd_"/worktrees/*/; do
  [ -d "$d" ] || continue
  [ -e "$d/index" ] && continue
  [ -e "$d/index.lock" ] && continue
  if [ "$mode" = "once" ] && [ -e "$flag" ]; then continue; fi
  c=$(cat "$counter" 2>/dev/null)
  echo $(( ${c:-0} + 1 )) > "$counter"
  touch "$flag" 2>/dev/null
  touch "$d/index.lock" 2>/dev/null
done
exit 0
`

func lockHoldingHook(t *testing.T, repo, mode string) string {
	t.Helper()
	hooks := t.TempDir()
	flag := filepath.Join(t.TempDir(), "held")
	counter := filepath.Join(t.TempDir(), "count")
	script := strings.NewReplacer(
		"__MODE__", mode,
		"__FLAG__", flag,
		"__COUNTER__", counter,
	).Replace(lockHookTemplate)
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte(script), 0o755))
	gitT(t, repo, "config", "core.hooksPath", hooks)
	return counter
}

func lockCount(t *testing.T, counter string) string {
	t.Helper()
	data, err := os.ReadFile(counter)
	require.NoError(t, err)
	return strings.TrimSpace(string(data))
}

func TestAddWorktreeRetriesWhenAnotherGitHoldsTheIndexLock(t *testing.T) {
	repo := branchRepo(t)
	counter := lockHoldingGitShim(t, "once")
	dir := filepath.Join(repo, ".worktrees", "lockretry")

	require.NoError(t, addWorktree(t.Context(), repo, dir, true, "lockretry", []string{"-b", "lockretry", dir, "main"}))

	assert.Equal(t, "2", lockCount(t, counter))
	assert.FileExists(t, filepath.Join(dir, "a.go"))
	assert.NotEmpty(t, gitT(t, repo, "branch", "--list", "lockretry"))
}

func TestAddWorktreeGivesUpAfterOneRetryAndCleansUp(t *testing.T) {
	repo := branchRepo(t)
	counter := lockHoldingGitShim(t, "always")
	dir := filepath.Join(repo, ".worktrees", "lockfail")

	err := addWorktree(t.Context(), repo, dir, true, "lockfail", []string{"-b", "lockfail", dir, "main"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "index.lock")
	assert.Equal(t, "2", lockCount(t, counter))
	assert.NoDirExists(t, dir)
	assert.Empty(t, gitT(t, repo, "branch", "--list", "lockfail"))
}

func TestAddWorktreeRetriesSeenPathWhenAnotherGitHoldsTheIndexLock(t *testing.T) {
	repo := branchRepo(t)
	counter := lockHoldingHook(t, repo, "once")
	dir := filepath.Join(repo, ".worktrees", "seenretry")

	require.NoError(t, addWorktree(t.Context(), repo, dir, false, "seenretry", []string{"-b", "seenretry", dir, "main"}))

	assert.Equal(t, "1", lockCount(t, counter))
	assert.FileExists(t, filepath.Join(dir, "a.go"))
	assert.NotEmpty(t, gitT(t, repo, "branch", "--list", "seenretry"))
}

func TestAddWorktreeSeenPathGivesUpAndCleansUp(t *testing.T) {
	repo := branchRepo(t)
	counter := lockHoldingHook(t, repo, "always")
	dir := filepath.Join(repo, ".worktrees", "seenfail")

	err := addWorktree(t.Context(), repo, dir, false, "seenfail", []string{"-b", "seenfail", dir, "main"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "index.lock")
	assert.Equal(t, "2", lockCount(t, counter))
	assert.NoDirExists(t, dir)
	assert.Empty(t, gitT(t, repo, "branch", "--list", "seenfail"))
}

func TestAddWorktreeCleanupKeepsAForeignBranchAndStaysQuiet(t *testing.T) {
	repo := branchRepo(t)
	gitT(t, repo, "branch", "keepme")
	keepTip := gitT(t, repo, "rev-parse", "keepme")
	dir := filepath.Join(repo, ".worktrees", "keepwt")

	err := addWorktree(t.Context(), repo, dir, false, "keepme", []string{"-b", "keepme", dir, "main"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "already exists")
	assert.NotContains(t, err.Error(), "not a working tree")
	assert.Equal(t, keepTip, gitT(t, repo, "rev-parse", "keepme"))
	assert.NoDirExists(t, dir)
}

func TestAddWorktreeLeavesATreeAnotherSessionMadeAtTheSameFolder(t *testing.T) {
	repo := branchRepo(t)
	dir := filepath.Join(repo, ".worktrees", "taken")
	gitT(t, repo, "worktree", "add", "-q", "-b", "theirs", dir, "main")
	dirty := filepath.Join(dir, "dirty.txt")
	require.NoError(t, os.WriteFile(dirty, []byte("work\n"), 0o600))

	err := addWorktree(t.Context(), repo, dir, false, "ours", []string{"-b", "ours", dir, "main"})

	require.ErrorContains(t, err, "already exists")
	assert.FileExists(t, dirty)
}
