package main_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neovim/go-client/nvim"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

type setup struct {
	missingFirst bool
	initLua      string
	link         bool
	sub          string
	plugins      []string
	theme        string
	second       bool
	idle         bool
}

type editor struct {
	h           *testutil.PluginHarness
	workspaceID string
	top         string
	repo        string
	repo2       string
	sessionID   string
	sock        string
}

func TestUnsavedListsModifiedBuffersWithoutStopping(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	v := dial(t, e.sock)
	require.NoError(t, v.Command("edit "+path))
	unsaved := func() []string {
		var names []string
		require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.unsaved", "workspaceId": e.workspaceID, "args": map[string]string{"root": e.repo}}, &names))
		return names
	}
	assert.Empty(t, unsaved())
	require.NoError(t, v.Command("normal! ix"))
	assert.Equal(t, []string{"a.go"}, unsaved())
	assert.Equal(t, []string{e.sessionID}, e.running(t))
}

func startEditor(t *testing.T) *editor {
	t.Helper()
	return startEditorIn(t, setup{})
}

func startEditorIn(t *testing.T, s setup) *editor {
	t.Helper()
	if _, err := exec.LookPath("nvim"); err != nil {
		t.Skip("nvim not in PATH")
	}
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(key, t.TempDir())
	}
	if s.initLua != "" {
		dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "clubmate-dev")
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "init.lua"), []byte(s.initLua), 0o600))
	}
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t)
	if s.theme != "" {
		_, err := h.Bus.Publish(t.Context(), "theme.changed", "test", json.RawMessage(s.theme))
		require.NoError(t, err)
	}
	h.Start(t, append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/editor-nvim", "plugins/editor-nvim/plugin.json")}, s.plugins...)...)
	top, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	if s.link {
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(top, link))
		top = link
	}
	repo := filepath.Join(top, s.sub)
	require.NoError(t, os.MkdirAll(repo, 0o700))
	repos := []string{repo}
	if s.missingFirst {
		repos = []string{t.TempDir(), repo}
	}
	repo2 := ""
	if s.second {
		repo2, err = filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		repos = append(repos, repo2)
	}
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", repos)
	require.NoError(t, err)
	if s.missingFirst {
		require.NoError(t, os.RemoveAll(repos[0]))
	}
	e := &editor{h: h, workspaceID: p.ID, top: top, repo: repo, repo2: repo2}
	t.Cleanup(func() { e.killAll(t) })
	var sub struct {
		Subscription string `json:"subscription"`
	}
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, &sub))
	if s.idle {
		return e
	}
	pane, err := h.ScreenClient(t).Open(t.Context(), p.ID, "editor-nvim.pane", sdui.Params{"root": repo})
	require.NoError(t, err)
	e.run(t, "start", map[string]string{"root": repo}, nil)
	pane.Wait(t, func(w *testutil.ScreenWindow) bool {
		var tree sdui.Node
		if json.Unmarshal(w.Tree(), &tree) != nil || len(tree.Children) != 2 || tree.Children[0].Type != "surface" {
			return false
		}
		e.sessionID, _ = tree.Children[0].Props["sessionId"].(string)
		return e.sessionID != ""
	})
	sess := h.GetSession(t, e.sessionID)
	assert.Equal(t, "nvim", sess.Title)
	assert.Equal(t, repo, sess.Cwd)
	require.GreaterOrEqual(t, len(sess.Command), 3)
	require.Equal(t, "--listen", sess.Command[len(sess.Command)-2])
	e.sock = sess.Command[len(sess.Command)-1]
	if s.initLua != "" {
		v := dial(t, e.sock)
		testutil.Eventually(t, func() bool { return eval[int](t, v, "v:vim_did_enter") == 1 }, 5*time.Second)
	}
	return e
}

func (e *editor) file(t *testing.T, rel string) string {
	t.Helper()
	path := filepath.Join(e.repo, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("line\n", 5)), 0o600))
	return path
}

func (e *editor) run(t *testing.T, name string, args, res any) {
	t.Helper()
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim." + name, "workspaceId": e.workspaceID, "args": args}, res))
}

func (e *editor) running(t *testing.T) []string {
	t.Helper()
	sessions, err := e.h.Svc.ListSessions(t.Context(), session.ListFilter{WorkspaceID: e.workspaceID, Owner: "editor-nvim"})
	require.NoError(t, err)
	var ids []string
	for _, s := range sessions {
		if s.State == session.StateRunning {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

func (e *editor) killAll(t *testing.T) {
	ctx := context.Background()
	sessions, err := e.h.Svc.ListSessions(ctx, session.ListFilter{Owner: "editor-nvim"})
	require.NoError(t, err)
	for _, s := range sessions {
		if s.State == session.StateRunning {
			assert.NoError(t, e.h.Svc.KillSession(ctx, s.ID))
		}
	}
}

func dial(t *testing.T, sock string) *nvim.Nvim {
	t.Helper()
	var v *nvim.Nvim
	testutil.Eventually(t, func() bool {
		var err error
		v, err = nvim.Dial(sock, nvim.DialLogf(func(string, ...any) {}))
		return err == nil
	}, 5*time.Second)
	t.Cleanup(func() { _ = v.Close() })
	return v
}

func eval[T any](t *testing.T, v *nvim.Nvim, expr string) T {
	t.Helper()
	var out T
	require.NoError(t, v.Eval(expr, &out))
	return out
}
