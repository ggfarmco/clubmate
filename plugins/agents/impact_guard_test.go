package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestPhoneMayDetachButCannotDiscardWorktree(t *testing.T) {
	f := startQuietGit(t)
	var child atomic.Bool
	f.h.Child = func(int) bool { return child.Load() }
	ws := f.workspace(t, newRepo(t))
	r := newRepo(t)
	_, err := f.h.Svc.AddRepo(t.Context(), ws, r, contract.FolderMeta{})
	require.NoError(t, err)
	path := addWorktree(t, r, "unmerged")
	file := filepath.Join(path, "scratch.go")
	write(t, file, "keep\n")
	var grant contract.GrantResult
	require.NoError(t, f.h.PluginCallResult(t, "remote", contract.MethodGrant, contract.GrantParams{Device: "testphone", Line: "line_1"}, &grant))
	child.Store(true)
	phone, err := rpc.Dial(t.Context(), f.h.Dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { phone.Close() })
	var signed contract.SignInResult
	require.NoError(t, phone.Call(t.Context(), contract.MethodSignIn, map[string]any{"app": contract.ClientApp{Build: "1", Protocol: contract.ClientProtocol}, "ticket": grant.Ticket}, &signed))
	require.False(t, signed.Subject.Local)
	c := testutil.NewScreenClient(phone)
	sheet, err := c.Open(t.Context(), ws, "agents.folders", sdui.Params{"root": r})
	require.NoError(t, err)
	var tree sdui.Node
	require.NoError(t, json.Unmarshal(sheet.Tree(), &tree))
	seen := tree.Children[0].Props["seen"]
	got, err := sheet.Act(t.Context(), "folderSheet/remove", "submit", map[string]any{"paths": []string{path}, "seen": seen})
	require.NoError(t, err)
	require.False(t, got.OK)
	require.Contains(t, got.Message, "Mac")
	require.FileExists(t, file)
	got, err = sheet.Act(t.Context(), "folderSheet/remove", "submit", map[string]any{"paths": []string{}, "seen": seen})
	require.NoError(t, err)
	require.True(t, got.OK, got.Message)
	require.FileExists(t, file)
	_, err = c.Open(t.Context(), ws, "agents.repos", sdui.Params{"request": r})
	require.Error(t, err)
}

func TestCleanupSubmitsOnlySafeDefaults(t *testing.T) {
	f := startQuietGit(t)
	l := f.landing(t, "merge", "pause", 1, 2, 3)
	l.settle(t)
	risky, open, clean := l.kids[0].Worktree, l.kids[1].Worktree, l.kids[2].Worktree
	file := filepath.Join(risky, "scratch.go")
	write(t, file, "keep")
	require.NoError(t, f.run(t, l.workspace, "agents.close", map[string]string{"session": l.kids[2].Session}, nil))
	sheet, err := f.h.ScreenClient(t).Open(t.Context(), l.workspace, "agents.cleanup", nil)
	require.NoError(t, err)
	var tree sdui.Node
	require.NoError(t, json.Unmarshal(sheet.Tree(), &tree))
	ticks := map[string]bool{}
	var paths []string
	for _, n := range sheetNodes(tree, "toggle") {
		if path, ok := strings.CutPrefix(n.ID, "cleanupSheet/tick/"); ok {
			ticks[path] = n.Props["value"] == true
			if ticks[path] {
				paths = append(paths, path)
			}
		}
	}
	require.Equal(t, map[string]bool{risky: false, open: false, clean: true}, ticks)
	got := act(t, sheet, "cleanupSheet/remove", "submit", map[string]any{"paths": paths, "seen": tree.Children[0].Props["seen"]})
	require.True(t, got.OK, got.Message)
	require.FileExists(t, file)
	require.DirExists(t, open)
	require.NoDirExists(t, clean)
}
