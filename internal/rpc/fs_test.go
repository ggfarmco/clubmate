package rpc_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
)

type fsChanged struct {
	Watch       string   `json:"watch"`
	WorkspaceID string   `json:"workspaceId"`
	Paths       []string `json:"paths"`
	Overflow    bool     `json:"overflow"`
}

func watchRepo(t *testing.T, configure ...func(*rpc.Server)) (*rpc.Client, string, string, string) {
	t.Helper()
	h := testutil.NewHarness(t)
	for _, f := range configure {
		f(h.Srv)
	}
	h.Start(t)
	repo := t.TempDir()
	gone := t.TempDir()
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{gone, repo})
	require.NoError(t, err)
	require.NoError(t, os.Remove(gone))
	c := h.Client(t)
	var w struct {
		Watch string `json:"watch"`
	}
	require.NoError(t, c.Call(t.Context(), "fs.watch", map[string]string{"workspaceId": p.ID}, &w))
	real, err := filepath.EvalSymlinks(repo)
	require.NoError(t, err)
	return c, p.ID, w.Watch, real
}

func awaitFS(t *testing.T, c *rpc.Client, change func(), cond func(fsChanged) bool) fsChanged {
	t.Helper()
	var got fsChanged
	testutil.Repeat(t, change, func() bool {
		for {
			select {
			case n := <-c.Notifications():
				if n.Method != "fs.changed" {
					continue
				}
				var ev fsChanged
				require.NoError(t, json.Unmarshal(n.Params, &ev))
				if cond(ev) {
					got = ev
					return true
				}
			default:
				return false
			}
		}
	}, 10*time.Second)
	return got
}

func writeFile(t *testing.T, path string) func() {
	return func() { require.NoError(t, os.WriteFile(path, []byte("a"), 0o644)) }
}

func TestFSWatchNotifies(t *testing.T) {
	c, workspaceID, watch, repo := watchRepo(t)
	a := filepath.Join(repo, "a.txt")
	ev := awaitFS(t, c, writeFile(t, a), func(ev fsChanged) bool { return slices.Contains(ev.Paths, a) })
	assert.Equal(t, watch, ev.Watch)
	assert.Equal(t, workspaceID, ev.WorkspaceID)
	assert.False(t, ev.Overflow)

	require.NoError(t, c.Call(t.Context(), "fs.unwatch", map[string]string{"watch": watch}, nil))
	for drained := false; !drained; {
		select {
		case <-c.Notifications():
		default:
			drained = true
		}
	}
	require.NoError(t, os.WriteFile(filepath.Join(repo, "b.txt"), []byte("b"), 0o644))
	select {
	case n := <-c.Notifications():
		assert.Failf(t, "unexpected notification", "%s %s", n.Method, n.Params)
	case <-time.After(testutil.Timeout(time.Second)):
	}
}

func TestFSWatchOverflow(t *testing.T) {
	c, _, _, repo := watchRepo(t, func(s *rpc.Server) { rpc.SetFSOverflow(s, 0) })
	ev := awaitFS(t, c, writeFile(t, filepath.Join(repo, "a.txt")), func(ev fsChanged) bool { return ev.Overflow })
	assert.Empty(t, ev.Paths)
}

func TestFSWatchWorktree(t *testing.T) {
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	main := t.TempDir()
	git(main, "init", "-q")
	git(main, "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(t.TempDir(), "wt")
	git(main, "worktree", "add", "-q", wt)

	h := testutil.NewHarness(t)
	h.Start(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{wt})
	require.NoError(t, err)
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "fs.watch", map[string]string{"workspaceId": p.ID}, nil))

	realMain, err := filepath.EvalSymlinks(main)
	require.NoError(t, err)
	awaitFS(t, c, func() { git(wt, "commit", "-q", "--allow-empty", "-m", "x") }, func(ev fsChanged) bool {
		return slices.ContainsFunc(ev.Paths, func(p string) bool { return strings.HasPrefix(p, filepath.Join(realMain, ".git")+"/") })
	})
}

func TestFSWatchCoversRoots(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t)
	repo, selected := t.TempDir(), t.TempDir()
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	_, err = h.Svc.SetWorktree(t.Context(), p.ID, repo, selected)
	require.NoError(t, err)
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "fs.watch", map[string]string{"workspaceId": p.ID}, nil))

	real, err := filepath.EvalSymlinks(selected)
	require.NoError(t, err)
	f := filepath.Join(real, "a.txt")
	awaitFS(t, c, writeFile(t, f), func(ev fsChanged) bool { return slices.Contains(ev.Paths, f) })
}

func TestFSWatchBareWorktreeFiltersGitInternals(t *testing.T) {
	git := func(dir string, args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	seed := t.TempDir()
	git(seed, "init", "-q", "-b", "main")
	git(seed, "commit", "-q", "--allow-empty", "-m", "init")
	bare := filepath.Join(t.TempDir(), "repo.git")
	git(seed, "clone", "-q", "--bare", seed, bare)
	wt := filepath.Join(t.TempDir(), "wt")
	git(bare, "worktree", "add", "-q", wt)

	h := testutil.NewHarness(t)
	h.Start(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{wt})
	require.NoError(t, err)
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "fs.watch", map[string]string{"workspaceId": p.ID}, nil))

	realBare, err := filepath.EvalSymlinks(bare)
	require.NoError(t, err)
	var paths []string
	awaitFS(t, c, func() { git(wt, "commit", "-q", "--allow-empty", "-m", "x") }, func(ev fsChanged) bool {
		paths = append(paths, ev.Paths...)
		return slices.ContainsFunc(paths, func(p string) bool {
			return strings.HasPrefix(p, realBare+"/refs/heads/") || strings.HasPrefix(p, realBare+"/worktrees/")
		})
	})
	assert.False(t, slices.ContainsFunc(paths, func(p string) bool { return strings.HasPrefix(p, realBare+"/objects/") }), paths)
}
