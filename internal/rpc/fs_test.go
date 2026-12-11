package rpc_test

import (
	"encoding/json"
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
	}, 20*time.Second)
	return got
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
