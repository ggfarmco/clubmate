package main_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const mainSlot = "lazygit.main"

func start(t *testing.T, path string) (*testutil.PluginHarness, string, string) {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	dir := testutil.BuildPluginDir(t, "clubmate/plugins/lazygit", "plugins/lazygit/plugin.json")
	h := testutil.NewHarness(t)
	t.Setenv("PATH", path)
	require.NoError(t, h.KV.Set(t.Context(), "core", "plugin.enabled.lazygit", json.RawMessage("true")))
	h.Start(t, dir)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	t.Cleanup(func() {
		sessions, err := h.Svc.ListSessions(context.Background(), session.ListFilter{Owner: "lazygit"})
		require.NoError(t, err)
		for _, s := range sessions {
			if s.State == session.StateRunning {
				assert.NoError(t, h.Svc.KillSession(context.Background(), s.ID))
			}
		}
	})
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	return h, p.ID, repo
}

func TestRunsLazygitInTheWorktree(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "lazygit")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\nexec cat\n"), 0o700))
	h, ws, repo := start(t, filepath.Dir(bin)+":/usr/bin:/bin")

	main := h.WaitSlot(t, ws, mainSlot, func(n sdui.Node) bool { return n.Type == "surface" })

	s := h.GetSession(t, main.Props["sessionId"].(string))
	assert.Equal(t, "lazygit", s.Title)
	assert.Equal(t, repo, s.Cwd)
	assert.Equal(t, []string{bin}, s.Command)
}

func TestMissingLazygitSaysSo(t *testing.T) {
	h, ws, _ := start(t, t.TempDir())

	h.WaitSlot(t, ws, mainSlot, func(n sdui.Node) bool {
		return n.Type == "empty" && n.Props["text"] == "lazygit not found in PATH"
	})
}
