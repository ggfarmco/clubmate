package main_test

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neovim/go-client/nvim"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"clubmate/internal/bus"
	"clubmate/internal/rpc"
	"clubmate/internal/session"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const (
	stubDiffview = `package.loaded["diffview.clubmate"] = {
  version = 4,
  open = function(opts)
    vim.g.dv_log = vim.list_extend(vim.g.dv_log or {}, { vim.json.encode(opts) })
    vim.cmd("tabnew")
    return vim.api.nvim_get_current_tabpage()
  end,
  info = function() return { labels = { left = "main", right = "Working tree" }, editable = true } end,
  entries = function() return { { path = "a.go", status = "M", kind = "modified", category = "code", additions = 1, deletions = 0, reviewed = false, stale = false, comments = 0 } } end,
  filters = function() return { code = { shown = true, count = 1 }, tests = { shown = false, count = 0 }, generated = { shown = false, count = 0 }, reviewed = { shown = true, count = 0 } } end,
  set_meta = function(tab, meta) vim.g.dv_meta = vim.json.encode(meta) end,
  subscribe = function() end,
  set_layout = function(layout) vim.g.dv_layout = layout end,
  reviews = function() return {} end,
}`
	mainSlot      = "editor-nvim.main"
	statusSlot    = "editor-nvim.status"
	reviewSlot    = "editor-nvim.review"
	restartWait   = 15 * time.Second
	blockedBudget = 3 * time.Second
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

func TestOpenFileAtLine(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, filepath.Join("-dir with space", "файл.go"))
	require.NoError(t, e.open(t, path, 3))
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool {
		return eval[string](t, v, "expand('%:p')") == path && eval[int](t, v, "line('.')") == 3
	}, 5*time.Second)
}

func TestSelectionReturnsVisualRange(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	require.NoError(t, os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0o600))
	require.NoError(t, e.open(t, path, 1))
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "expand('%:p')") == path }, 5*time.Second)
	err := e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.selection", "workspaceId": e.workspaceID}, nil)
	assert.ErrorContains(t, err, "no selection")
	require.NoError(t, v.Command("call setpos(\"'<\", [0, 1, 3, 0])"))
	require.NoError(t, v.Command("call setpos(\"'>\", [0, 2, 2, 0])"))
	var got struct {
		Path      string `json:"path"`
		StartLine int    `json:"startLine"`
		EndLine   int    `json:"endLine"`
		Text      string `json:"text"`
	}
	e.run(t, "selection", nil, &got)
	assert.Equal(t, path, got.Path)
	assert.Equal(t, 1, got.StartLine)
	assert.Equal(t, 2, got.EndLine)
	assert.Equal(t, "pha\nbe", got.Text)
}

func TestChecktimeReloadsBuffer(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	require.NoError(t, e.open(t, path, 1))
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "expand('%:p')") == path }, 5*time.Second)
	require.NoError(t, os.WriteFile(path, []byte("changed\n"), 0o600))
	e.run(t, "checktime", map[string]string{"root": e.repo}, nil)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "getline(1)") == "changed" }, 5*time.Second)
}

func TestChecktimeKeepsModifiedBuffer(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	require.NoError(t, e.open(t, path, 1))
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "expand('%:p')") == path }, 5*time.Second)
	require.NoError(t, v.Command("normal! Iunsaved "))
	require.NoError(t, os.WriteFile(path, []byte("changed\n"), 0o600))
	e.run(t, "checktime", map[string]string{"root": e.repo}, nil)
	assert.False(t, eval[bool](t, v, "nvim_get_mode().blocking"))
	assert.Equal(t, "unsaved line", eval[string](t, v, "getline(1)"))
}

func TestChecktimeLoadsFileCreatedAfterOpen(t *testing.T) {
	e := startEditor(t)
	path := filepath.Join(e.repo, "new.txt")
	require.NoError(t, e.open(t, e.file(t, "a.go"), 1))
	v := dial(t, e.sock)
	require.NoError(t, v.Command("edit "+path))
	require.NoError(t, os.WriteFile(path, []byte("created\n"), 0o600))
	e.run(t, "checktime", map[string]string{"root": e.repo}, nil)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "getline(1)") == "created" }, 5*time.Second)
	assert.False(t, eval[bool](t, v, "nvim_get_mode().blocking"))
}

func TestOpenWithColumn(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("0123456789\n", 5)), 0o600))
	v := dial(t, e.sock)
	for _, tc := range []struct{ col, want int }{{5, 4}, {99, 9}} {
		require.NoError(t, e.openAt(t, path, 3, tc.col))
		testutil.Eventually(t, func() bool {
			var pos [2]int
			require.NoError(t, v.Call("nvim_win_get_cursor", &pos, 0))
			return pos == [2]int{3, tc.want}
		}, 5*time.Second)
	}
}

func TestQuickfix(t *testing.T) {
	e := startEditor(t)
	a, b := e.file(t, "a.go"), e.file(t, "b.go")
	v := dial(t, e.sock)
	c := e.h.Client(t)
	quickfix := func(items ...map[string]any) error {
		args := map[string]any{"title": "Search: foo", "items": items}
		return c.Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.quickfix", "workspaceId": e.workspaceID, "args": args}, nil)
	}
	require.ErrorContains(t, quickfix(map[string]any{"path": "a.go", "line": 1}), "absolute")
	drain(c)
	long := map[string]any{"path": "/" + strings.Repeat("a", 4000), "line": 1}
	require.ErrorContains(t, quickfix(slices.Repeat([]map[string]any{long}, 600)...), "MiB")
	drain(c)
	require.NoError(t, quickfix(map[string]any{"path": a, "line": 2, "col": 3, "text": "line"}, map[string]any{"path": b, "line": 4}))
	testutil.Eventually(t, func() bool {
		return eval[map[string]any](t, v, "getqflist({'title': 1, 'size': 1})")["size"] == int64(2)
	}, 5*time.Second)
	assert.Equal(t, "Search: foo", eval[string](t, v, "getqflist({'title': 1}).title"))
	const entries = "map(getqflist(), {_, e -> [fnamemodify(bufname(e.bufnr), ':p'), e.lnum, e.col, e.text]})"
	assert.Equal(t, [][]any{{a, int64(2), int64(3), "line"}, {b, int64(4), int64(0), ""}}, eval[[][]any](t, v, entries))
	assert.Equal(t, []any{int64(1), ""}, eval[[]any](t, v, "[getqflist({'winid': 1}).winid > 0, &buftype]"))
	n, ok := nextFocus(c, 5*time.Second)
	require.True(t, ok, "no ui.focus notification")
	var focus struct {
		Section string `json:"section"`
		Slot    string `json:"slot"`
	}
	require.NoError(t, json.Unmarshal(n.Params, &focus))
	assert.Equal(t, "editor-nvim", focus.Section)
	assert.Equal(t, mainSlot, focus.Slot)
}

func TestQuickfixCapsFiles(t *testing.T) {
	e := startEditor(t)
	v := dial(t, e.sock)
	items := make([]map[string]any, 0, 1003)
	for i := range 1001 {
		items = append(items, map[string]any{"path": filepath.Join(e.repo, "d", strconv.Itoa(i)+".go"), "line": 1})
	}
	items = append(items, map[string]any{"path": filepath.Join(e.repo, "d", "0.go"), "line": 2})
	args := map[string]any{"title": "Search: foo", "items": items}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.quickfix", "workspaceId": e.workspaceID, "args": args}, nil))
	start := time.Now()
	eval[int](t, v, "1")
	assert.Less(t, time.Since(start), testutil.Timeout(blockedBudget))
	testutil.Eventually(t, func() bool { return eval[int](t, v, "getqflist({'size': 1}).size") == 1001 }, 20*time.Second)
	assert.Equal(t, "Search: foo (first 1000 files)", eval[string](t, v, "getqflist({'title': 1}).title"))
	assert.Equal(t, []any{"0.go", int64(2)}, eval[[]any](t, v, "[fnamemodify(bufname(getqflist()[-1].bufnr), ':t'), getqflist()[-1].lnum]"))
}

func TestOpenLightFiles(t *testing.T) {
	e := startEditor(t)
	v := dial(t, e.sock)
	require.ErrorContains(t, e.open(t, filepath.Join(e.repo, "a\nb.go"), 1), "line breaks")
	big := e.file(t, filepath.Join("-dir with space", "big файл.go"))
	require.NoError(t, os.WriteFile(big, []byte(strings.Repeat("line\n", 6*1024*1024/5)), 0o600))
	blob := e.file(t, "blob.go")
	require.NoError(t, os.WriteFile(blob, []byte("a\x00b\n"), 0o600))
	for _, path := range []string{big, blob} {
		require.NoError(t, e.open(t, path, 1))
		testutil.Eventually(t, func() bool {
			return eval[string](t, v, "expand('%:p')") == path
		}, 10*time.Second)
		assert.Empty(t, eval[string](t, v, "&filetype"))
		assert.Equal(t, 0, eval[int](t, v, "&swapfile"))
		assert.True(t, eval[bool](t, v, "b:clubmate_light"))
	}
	e.h.WaitSlot(t, e.workspaceID, statusSlot, func(n sdui.Node) bool { return hasBadge(n, "light") })
	small := e.file(t, "small.go")
	require.NoError(t, e.open(t, small, 1))
	testutil.Eventually(t, func() bool {
		return eval[string](t, v, "expand('%:p')") == small && eval[string](t, v, "&filetype") == "go"
	}, 5*time.Second)
}

func TestOpenFailureShowsInStatus(t *testing.T) {
	e := startEditorIn(t, setup{initLua: "vim.o.hidden = false"})
	first := e.file(t, "a.go")
	require.NoError(t, e.open(t, first, 1))
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "expand('%:p')") == first }, 5*time.Second)
	require.NoError(t, v.Command("normal! ix"))
	require.NoError(t, e.open(t, e.file(t, "b.go"), 1))
	e.h.WaitSlot(t, e.workspaceID, statusSlot, func(n sdui.Node) bool { return hasBadge(n, "open failed") && hasBadge(n, "E37") })
}

func TestNvimInitsWithoutUI(t *testing.T) {
	e := startEditor(t)
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool { return eval[int](t, v, "v:vim_did_enter") == 1 }, 5*time.Second)
}

func TestBlockedNvimTimesOut(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	require.NoError(t, e.open(t, path, 1))
	v := dial(t, e.sock)
	_, err := v.Input(`:echo "a\nb"<CR>`)
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		m, err := v.Mode()
		require.NoError(t, err)
		return m.Blocking
	}, 5*time.Second)
	start := time.Now()
	require.ErrorContains(t, e.open(t, e.file(t, "b.go"), 1), "Neovim is waiting for input")
	assert.Less(t, time.Since(start), testutil.Timeout(blockedBudget))
	_, err = v.Input("<CR>")
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		m, err := v.Mode()
		return err == nil && !m.Blocking
	}, 5*time.Second)
	testutil.Never(t, func() bool { return eval[string](t, v, "expand('%:p')") != path }, 400*time.Millisecond)
	require.NoError(t, e.open(t, path, 2))
}

func TestPluginRestartReconnects(t *testing.T) {
	e := startEditor(t)
	first := e.file(t, "a.go")
	require.NoError(t, e.open(t, first, 1))
	pid := eval[int](t, dial(t, e.sock), "getpid()")
	plugins := e.h.Sup.PIDs()
	require.Len(t, plugins, 1)
	require.NoError(t, unix.Kill(plugins[0], unix.SIGKILL))
	second := e.file(t, "b.go")
	testutil.Eventually(t, func() bool {
		restarted := e.h.Sup.PIDs()
		return len(restarted) == 1 && restarted[0] != plugins[0] && e.open(t, second, 1) == nil
	}, restartWait)
	v := dial(t, e.sock)
	assert.Equal(t, second, eval[string](t, v, "expand('%:p')"))
	assert.Equal(t, pid, eval[int](t, v, "getpid()"))
	assert.Equal(t, []string{e.sessionID}, e.running(t))
}

func TestStartOnlyOnCommand(t *testing.T) {
	e := startEditorIn(t, setup{idle: true})
	e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool { return hasText(n, "nvim is not running") })
	testutil.Never(t, func() bool { return len(e.running(t)) > 0 }, time.Second)
	assert.Empty(t, e.instances(t))

	e.run(t, "start", nil, nil)

	running := e.running(t)
	require.Len(t, running, 1)
	assert.Equal(t, []instance{{Root: e.repo, Session: running[0], State: "running"}}, e.instances(t))
}

func TestStartRefusesRootOutsideTheWorkspace(t *testing.T) {
	e := startEditorIn(t, setup{idle: true})

	err := e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.start", "workspaceId": e.workspaceID, "args": map[string]string{"root": t.TempDir()}}, nil)

	require.ErrorContains(t, err, "not in a folder or worktree of the workspace")
	assert.Empty(t, e.running(t))
	assert.Empty(t, e.instances(t))
}

func TestRestartDropsStoredInstancesOfDeletedWorkspace(t *testing.T) {
	e := startEditorIn(t, setup{idle: true})
	gone, err := e.h.Svc.CreateWorkspace(t.Context(), "gone", []string{e.repo})
	require.NoError(t, err)
	require.NoError(t, e.h.Svc.DeleteWorkspace(t.Context(), gone.ID))
	key := "instances/" + gone.ID
	require.NoError(t, e.h.KV.Set(t.Context(), "editor-nvim", key, json.RawMessage(`["`+e.repo+`"]`)))

	require.NoError(t, e.h.Sup.Restart("editor-nvim"))

	testutil.Eventually(t, func() bool {
		_, found, err := e.h.KV.Get(t.Context(), "editor-nvim", key)
		return err == nil && !found
	}, restartWait)
}

func TestInstanceExitIsPublished(t *testing.T) {
	e := startEditor(t)
	require.NoError(t, e.h.Svc.CheckTransitions(t.Context()))
	_ = dial(t, e.sock).Command("cq")
	testutil.Eventually(t, func() bool { return e.h.GetSession(t, e.sessionID).State != session.StateRunning }, 5*time.Second)
	require.NoError(t, e.h.Svc.CheckTransitions(t.Context()))

	exited := []instance{{Root: e.repo, State: "exited"}}
	testutil.WaitEvents(t, e.h.Bus, "editor-nvim.instances", func(ev []bus.Event) bool {
		var last struct {
			Workspace string     `json:"workspace"`
			Instances []instance `json:"instances"`
		}
		return len(ev) > 0 && json.Unmarshal(ev[len(ev)-1].Payload, &last) == nil &&
			last.Workspace == e.workspaceID && slices.Equal(exited, last.Instances)
	})
	e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool { return hasNode(n, "restart") })
	testutil.Never(t, func() bool { return len(e.running(t)) > 0 }, time.Second)

	require.NoError(t, e.h.Sup.Restart("editor-nvim"))
	testutil.WaitEvents(t, e.h.Bus, "editor-nvim.ready", func(ev []bus.Event) bool { return len(ev) == 2 })
	testutil.Eventually(t, func() bool { return slices.Equal(exited, e.instances(t)) }, restartWait)
	assert.Empty(t, e.running(t))
}

func TestCleanExitClosesTheNvim(t *testing.T) {
	e := startEditor(t)
	require.NoError(t, e.h.Svc.CheckTransitions(t.Context()))
	_ = dial(t, e.sock).Command("qa")
	testutil.Eventually(t, func() bool { return e.h.GetSession(t, e.sessionID).State != session.StateRunning }, 5*time.Second)
	require.NoError(t, e.h.Svc.CheckTransitions(t.Context()))

	e.waitClosed(t)
	e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool { return hasText(n, "nvim is not running") })
	assert.Empty(t, e.instances(t))
	testutil.Never(t, func() bool { return len(e.running(t)) > 0 }, time.Second)
}

func TestCloseStopsTheNvimWithoutBlockingAStart(t *testing.T) {
	e := startEditor(t)

	e.run(t, "close", map[string]any{"root": e.repo}, nil)

	e.waitClosed(t)
	testutil.Eventually(t, func() bool { return len(e.running(t)) == 0 }, 5*time.Second)
	assert.Empty(t, e.instances(t))
	require.NoError(t, e.open(t, e.file(t, "a.go"), 1))
	assert.Len(t, e.running(t), 1)
}

func TestCloseRefusesUnsavedBuffersUnlessSavedOrForced(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	quit := func(args map[string]any) error {
		args["root"] = e.repo
		return e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.close", "workspaceId": e.workspaceID, "args": args}, nil)
	}
	edit := func() {
		require.NoError(t, e.open(t, path, 1))
		v := dial(t, e.sock)
		testutil.Eventually(t, func() bool { return eval[string](t, v, "expand('%:p')") == path }, 5*time.Second)
		require.NoError(t, v.Command("normal! ix"))
	}
	content := func() string {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(raw)
	}
	edit()

	require.ErrorContains(t, quit(map[string]any{}), "unsaved buffers: a.go")
	assert.Equal(t, []string{e.sessionID}, e.running(t))
	require.NoError(t, quit(map[string]any{"save": true}))
	testutil.Eventually(t, func() bool { return len(e.running(t)) == 0 }, 5*time.Second)
	assert.True(t, strings.HasPrefix(content(), "xline"), content())

	edit()
	require.NoError(t, quit(map[string]any{"force": true}))
	testutil.Eventually(t, func() bool { return len(e.running(t)) == 0 }, 5*time.Second)
	assert.True(t, strings.HasPrefix(content(), "xline"), content())
}

func TestInstancesListsEachRoot(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{})
	var started instance
	e.run(t, "start", map[string]string{"root": wt}, &started)
	want := []instance{{Root: e.repo, Session: e.sessionID, State: "running"}, {Root: wt, Session: started.Session, State: "running"}}
	assert.Equal(t, want, e.instances(t))

	require.NoError(t, e.h.Sup.Restart("editor-nvim"))
	testutil.WaitEvents(t, e.h.Bus, "editor-nvim.ready", func(ev []bus.Event) bool { return len(ev) == 2 })

	testutil.Eventually(t, func() bool { return slices.Equal(want, e.instances(t)) }, restartWait)
}

func TestServerExitsWhenHostStopsAndExitErrors(t *testing.T) {
	e := startEditor(t)
	v := dial(t, e.sock)
	pid := eval[int](t, v, "getpid()")
	t.Cleanup(func() { _ = unix.Kill(pid, unix.SIGKILL) })
	shada := filepath.Join(eval[string](t, v, "stdpath('state')"), "shada")
	require.NoError(t, os.MkdirAll(shada, 0o700))
	require.NoError(t, os.Chmod(shada, 0o500))
	t.Cleanup(func() { _ = os.Chmod(shada, 0o700) })
	require.NoError(t, unix.Kill(e.h.GetSession(t, e.sessionID).HostPID, unix.SIGTERM))
	testutil.Eventually(t, func() bool { return unix.Kill(pid, 0) == unix.ESRCH }, 5*time.Second)
}

func TestRestartRefusesUnsavedBuffers(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	require.NoError(t, e.open(t, path, 1))
	require.NoError(t, dial(t, e.sock).Command("normal! ix"))
	restart := func(args any) error {
		return e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.restart", "workspaceId": e.workspaceID, "args": args}, nil)
	}
	require.ErrorContains(t, restart(nil), "unsaved buffers: a.go")
	assert.Equal(t, []string{e.sessionID}, e.running(t))
	require.NoError(t, restart(map[string]any{"force": true}))
	main := e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool {
		return n.Type == "surface" && n.Props["sessionId"] != e.sessionID
	})
	assert.Equal(t, []string{main.Props["sessionId"].(string)}, e.running(t))
}

func TestRestartFailsClosedWhenNvimBlocks(t *testing.T) {
	e := startEditor(t)
	v := dial(t, e.sock)
	_, err := v.Input(`:echo "a\nb"<CR>`)
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		m, err := v.Mode()
		require.NoError(t, err)
		return m.Blocking
	}, 5*time.Second)
	restart := func(args any) error {
		return e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.restart", "workspaceId": e.workspaceID, "args": args}, nil)
	}
	require.ErrorContains(t, restart(nil), "unsaved buffers: unknown (nvim not responding)")
	assert.Equal(t, []string{e.sessionID}, e.running(t))
	require.NoError(t, restart(map[string]any{"force": true}))
	main := e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool {
		return n.Type == "surface" && n.Props["sessionId"] != e.sessionID
	})
	assert.Equal(t, []string{main.Props["sessionId"].(string)}, e.running(t))
}

func TestHookCreatesNoKeymaps(t *testing.T) {
	e := startEditor(t)
	v := dial(t, e.sock)
	ref, err := nvim.NewChildProcess(nvim.ChildProcessArgs("--embed", "--headless", "-i", "NONE", "--clean"), nvim.ChildProcessLogf(func(string, ...any) {}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = ref.Close() })
	for _, n := range []*nvim.Nvim{v, ref} {
		testutil.Eventually(t, func() bool { return eval[int](t, n, "v:vim_did_enter") == 1 }, 5*time.Second)
	}
	const lhs = "map(nvim_get_keymap('n'), {_, m -> m.lhs})"
	assert.Empty(t, eval[string](t, v, "maparg('<C-H>', 'n')"))
	assert.Equal(t, eval[string](t, ref, "maparg('<C-L>', 'n')"), eval[string](t, v, "maparg('<C-L>', 'n')"))
	assert.ElementsMatch(t, eval[[]string](t, ref, lhs), eval[[]string](t, v, lhs))
}

func TestDiffviewOpensCheckpoint(t *testing.T) {
	e := startEditorIn(t, setup{initLua: stubDiffview, sub: "repo dir"})
	v := dial(t, e.sock)
	c := e.h.Client(t)
	sha := strings.Repeat("0123456789", 4)
	drain(c)
	e.run(t, "diffview", map[string]any{"cwd": e.repo, "rev": sha, "turn": 3}, nil)
	want := map[string]any{"cwd": e.repo, "base": sha, "labels": map[string]any{"left": "Before turn 3"}}
	testutil.Eventually(t, func() bool { return len(eval[[]string](t, v, "get(g:, 'dv_log', [])")) == 1 }, 5*time.Second)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(eval[[]string](t, v, "g:dv_log")[0]), &got))
	delete(got, "host")
	assert.Equal(t, want, got)
	n, ok := nextFocus(c, 5*time.Second)
	require.True(t, ok, "no ui.focus notification")
	var focus struct {
		Section string `json:"section"`
		Slot    string `json:"slot"`
	}
	require.NoError(t, json.Unmarshal(n.Params, &focus))
	assert.Equal(t, []string{"editor-nvim", mainSlot}, []string{focus.Section, focus.Slot})
	e.h.WaitSlot(t, e.workspaceID, statusSlot, func(n sdui.Node) bool { return hasNode(n, "status/send") })
}

func TestReviewSlotIsRenderedBeforeAnyReview(t *testing.T) {
	e := startEditor(t)
	e.h.WaitSlot(t, e.workspaceID, reviewSlot, func(n sdui.Node) bool { return n.Type == "empty" })
}

func TestDiffviewRejectsRange(t *testing.T) {
	e := startEditorIn(t, setup{initLua: stubDiffview})
	v := dial(t, e.sock)
	err := e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.diffview", "workspaceId": e.workspaceID, "args": map[string]any{"cwd": e.repo, "rev": "a...b"}}, nil)
	require.ErrorContains(t, err, "rev must be a commit sha")
	assert.Equal(t, 0, eval[int](t, v, "exists('g:dv_log')"))
}

func TestDiffviewAndReviewShowRefuseAnAgentSessionCaller(t *testing.T) {
	e := startEditorIn(t, setup{initLua: stubDiffview})
	v := dial(t, e.sock)
	call := func(command string, args map[string]any) error {
		return e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": e.workspaceID, "caller": "agt_0123456789abcdef", "args": args}, nil)
	}

	require.ErrorContains(t, call("editor-nvim.diffview", map[string]any{"cwd": e.repo, "rev": "abcdef0"}), "user-only")
	require.ErrorContains(t, call("editor-nvim.review-show", map[string]any{"id": "rv_00000000"}), "user-only")
	testutil.Never(t, func() bool { return eval[int](t, v, "exists('g:dv_log')") != 0 }, testutil.Timeout(300*time.Millisecond))
}

func TestDiffviewOpensInOwningWorktree(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{initLua: stubDiffview})
	sha := strings.TrimSpace(gitIn(t, e.top, "rev-parse", "HEAD"))
	e.run(t, "diffview", map[string]any{"cwd": wt, "rev": sha}, nil)
	p, err := e.h.Svc.GetWorkspace(t.Context(), e.workspaceID)
	require.NoError(t, err)
	assert.Equal(t, e.repo, p.Folders[0].Root())
	v := dial(t, listenSocket(e.sessionAt(t, wt)))
	testutil.Eventually(t, func() bool { return len(eval[[]string](t, v, "get(g:, 'dv_log', [])")) == 1 }, 5*time.Second)
	assert.Equal(t, 0, eval[int](t, dial(t, e.sock), "exists('g:dv_log')"))
}

func TestDiffviewOpensBranchMergeBase(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{initLua: stubDiffview})
	fork := strings.TrimSpace(gitIn(t, e.top, "rev-parse", "HEAD"))
	base := strings.TrimSpace(gitIn(t, e.top, "rev-parse", "--abbrev-ref", "HEAD"))
	require.NoError(t, os.WriteFile(filepath.Join(wt, "b.go"), []byte("b\n"), 0o600))
	gitIn(t, wt, "add", ".")
	gitIn(t, wt, "commit", "-qm", "b")
	e.run(t, "diffview", map[string]any{"cwd": wt, "base": base}, nil)
	v := dial(t, listenSocket(e.sessionAt(t, wt)))
	testutil.Eventually(t, func() bool { return len(eval[[]string](t, v, "get(g:, 'dv_log', [])")) == 1 }, 5*time.Second)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(eval[[]string](t, v, "g:dv_log")[0]), &got))
	assert.Equal(t, []any{fork, map[string]any{"left": base}, base}, []any{got["base"], got["labels"], got["host"].(map[string]any)["base"]})
	err := e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.diffview", "workspaceId": e.workspaceID, "args": map[string]any{"cwd": wt, "rev": fork, "base": base}}, nil)
	require.ErrorContains(t, err, "pass a commit sha as rev or a branch as base")
}

func TestDiffviewMissingShowsOpenFailed(t *testing.T) {
	e := startEditor(t)
	err := e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.diffview", "workspaceId": e.workspaceID, "args": map[string]any{"cwd": e.repo, "rev": "abcdef0"}}, nil)
	require.ErrorContains(t, err, "diffview host API v4 is not available")
	e.h.WaitSlot(t, e.workspaceID, statusSlot, func(n sdui.Node) bool { return hasBadge(n, "open failed: diffview host API v4 is not available") })
}

func TestReviewCommandOpensMergeBaseForTheCaller(t *testing.T) {
	tools := filepath.Join(t.TempDir(), "tools")
	require.NoError(t, os.Mkdir(tools, 0o700))
	nrev := `#!/bin/sh
echo '[{"id":1,"file":"a.go","side":"new","line_start":1,"line_end":1,"type":"issue","text":"x","status":"open","line_text":"line"}]'
`
	require.NoError(t, os.WriteFile(filepath.Join(tools, "nrev"), []byte(nrev), 0o700))
	t.Setenv("CLUBMATE_RESOURCES", filepath.Dir(tools))
	e, wt := startWorktreeEditor(t, setup{initLua: stubDiffview, plugins: []string{fakeAgentsWith(t, "")}})
	waitAgents(t, e)
	fork := strings.TrimSpace(gitIn(t, e.top, "rev-parse", "HEAD"))
	base := strings.TrimSpace(gitIn(t, e.top, "rev-parse", "--abbrev-ref", "HEAD"))
	require.NoError(t, os.WriteFile(filepath.Join(wt, "b.go"), []byte("b\n"), 0o600))
	gitIn(t, wt, "add", ".")
	gitIn(t, wt, "commit", "-qm", "b")
	var res struct {
		ID       string `json:"id"`
		Worktree string `json:"worktree"`
		Base     string `json:"base"`
		Head     string `json:"head"`
		Offered  bool   `json:"offered"`
	}
	c := e.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.workspaceID}, nil))
	drain(c)
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.review", "workspaceId": e.workspaceID, "agent": true, "caller": "agt_1", "args": map[string]any{"head": "feat", "base": base}}, &res))
	assert.True(t, res.Offered)
	assert.Equal(t, contract.OfferRequest{Session: "agt_1", Tool: contract.OfferReview, Label: "Open the review of feat", Detail: "1 file · 1 comment", Args: contract.OfferArgs{Root: wt, Review: res.ID}}, offers(t, e, 1)[0])
	notMoved(t, c)
	assert.Regexp(t, `^rv_[0-9a-f]{8}$`, res.ID)
	assert.Equal(t, []string{wt, base, ""}, []string{res.Worktree, res.Base, res.Head})
	v := dial(t, listenSocket(e.sessionAt(t, wt)))
	testutil.Eventually(t, func() bool { return len(eval[[]string](t, v, "get(g:, 'dv_log', [])")) == 1 }, 5*time.Second)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(eval[[]string](t, v, "g:dv_log")[0]), &got))
	assert.Equal(t, map[string]any{
		"cwd": wt, "base": fork, "labels": map[string]any{"left": base},
		"host": map[string]any{"id": res.ID, "worktree": wt, "base": base, "head": ""},
	}, got)
	testutil.Eventually(t, func() bool { return eval[int](t, v, "exists('g:dv_meta')") == 1 }, 5*time.Second)
	var meta map[string]any
	require.NoError(t, json.Unmarshal([]byte(eval[string](t, v, "g:dv_meta")), &meta))
	assert.Equal(t, map[string]any{"subtitle": "Claude · Coder", "base": "main", "changes": "feat · working tree", "recipient": "a new session", "sent": 0.0}, meta)
	want := map[string]any{"workspaceId": e.workspaceID, "id": res.ID, "worktree": wt, "base": base, "head": "", "opener": "agt_1", "recipient": "", "reviewed": 0.0, "total": 1.0, "open": 1.0, "sent": 0.0, "closed": false, "comments": []any{map[string]any{"id": 1.0, "status": "open"}}}
	testutil.WaitEvents(t, e.h.Bus, "editor-nvim.review", func(events []bus.Event) bool {
		var p map[string]any
		return len(events) > 0 && json.Unmarshal(events[len(events)-1].Payload, &p) == nil && assert.ObjectsAreEqual(want, p)
	})
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": e.workspaceID, "slot": reviewSlot, "nodeId": "review", "action": "layout", "value": "inline"}, nil))
	testutil.Eventually(t, func() bool { return eval[string](t, v, "get(g:, 'dv_layout', '')") == "inline" }, 5*time.Second)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": e.workspaceID, "scratchRoot": wt}, nil))
	e.h.WaitSlot(t, e.workspaceID, statusSlot, func(n sdui.Node) bool {
		send, ok := nodeByID(n, "status/send")
		return ok && send.Props["disabled"] == nil
	})
}

func TestRestartIgnoresScratchBuffers(t *testing.T) {
	e := startEditor(t)
	require.NoError(t, dial(t, e.sock).Command("setlocal buftype=nofile | normal! ix"))
	err := e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.restart", "workspaceId": e.workspaceID}, nil)
	require.NoError(t, err)
	e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool {
		return n.Type == "surface" && n.Props["sessionId"] != e.sessionID
	})
}

func TestMissingFirstRepoStartsInNext(t *testing.T) {
	e := startEditorIn(t, setup{missingFirst: true})
	assert.Equal(t, e.repo, e.h.GetSession(t, e.sessionID).Cwd)
}

func TestScratchRootPicksTheShownNvim(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{})
	pid := eval[int](t, dial(t, e.sock), "getpid()")
	feat := e.scratch(t, wt)
	assert.Equal(t, wt, eval[string](t, dial(t, listenSocket(feat)), "getcwd()"))
	assert.Equal(t, e.sessionID, e.scratch(t, "").ID)
	assert.Equal(t, pid, eval[int](t, dial(t, e.sock), "getpid()"))
	assert.ElementsMatch(t, []string{e.sessionID, feat.ID}, e.running(t))
}

func TestOpenRoutesToOwningWorktree(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{link: true, sub: "sub"})
	path := filepath.Join(e.top, ".worktrees", "feat", "sub", "a.go")
	open := func(agent bool) {
		require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.open", "workspaceId": e.workspaceID, "agent": agent, "args": map[string]any{"path": path, "focus": true}}, nil))
	}
	c := e.h.Client(t)
	drain(c)
	open(true)
	_, focused := nextFocus(c, 500*time.Millisecond)
	assert.False(t, focused, "an agent's open must not move the Mac")

	open(false)

	n, ok := nextFocus(c, 5*time.Second)
	require.True(t, ok, "no ui.focus notification")
	var focus struct {
		Root string `json:"root"`
	}
	require.NoError(t, json.Unmarshal(n.Params, &focus))
	assert.Equal(t, filepath.Join(wt, "sub"), focus.Root)
	p, err := e.h.Svc.GetWorkspace(t.Context(), e.workspaceID)
	require.NoError(t, err)
	assert.Equal(t, e.repo, p.Folders[0].Root())
	v := dial(t, listenSocket(e.sessionAt(t, filepath.Join(wt, "sub"))))
	real, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "resolve(expand('%:p'))") == real }, 5*time.Second)
	assert.Equal(t, 0, eval[int](t, dial(t, e.sock), "bufexists('"+path+"')"))
}

func TestOpenIgnoresForeignWorktreeList(t *testing.T) {
	e, _ := startWorktreeEditor(t, setup{})
	foreign, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	out, err := exec.Command("git", "-C", foreign, "init", "-q").CombinedOutput()
	require.NoError(t, err, string(out))
	entry := filepath.Join(foreign, ".git", "worktrees", "x")
	require.NoError(t, os.MkdirAll(entry, 0o700))
	for name, content := range map[string]string{"gitdir": filepath.Join(e.repo, ".git") + "\n", "commondir": "../..\n", "HEAD": "ref: refs/heads/main\n"} {
		require.NoError(t, os.WriteFile(filepath.Join(entry, name), []byte(content), 0o600))
	}
	path := filepath.Join(foreign, "x.go")
	require.NoError(t, os.WriteFile(path, []byte("x\n"), 0o600))
	require.NoError(t, e.open(t, path, 1))
	p, err := e.h.Svc.GetWorkspace(t.Context(), e.workspaceID)
	require.NoError(t, err)
	assert.Equal(t, e.repo, p.Folders[0].Root())
}

func TestStopRootRefusesUnsaved(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{})
	pid := eval[int](t, dial(t, e.sock), "getpid()")
	feat := e.scratch(t, wt)
	path := filepath.Join(wt, "a.go")
	require.NoError(t, e.open(t, path, 1))
	v := dial(t, listenSocket(feat))
	testutil.Eventually(t, func() bool { return eval[string](t, v, "expand('%:p')") == path }, 5*time.Second)
	require.NoError(t, v.Command("normal! ix"))
	e.scratch(t, "")
	run := func(id string, args any) error {
		return e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": e.workspaceID, "args": args}, nil)
	}
	unsaved := func(root string) []string {
		var names []string
		e.run(t, "unsaved", map[string]string{"root": root}, &names)
		return names
	}
	assert.Empty(t, unsaved(e.repo))
	assert.Len(t, unsaved(wt), 1)
	require.ErrorContains(t, run("editor-nvim.restart", nil), "unsaved buffers: .worktrees/feat/a.go")
	require.NoError(t, run("editor-nvim.guard-switch", map[string]any{"root": e.repo}))
	require.ErrorContains(t, run("editor-nvim.guard-switch", map[string]any{"root": wt}), "Save or discard unsaved changes first: .worktrees/feat/a.go")
	require.ErrorContains(t, run("editor-nvim.stop-root", map[string]any{"root": wt}), "unsaved buffers:")
	require.NoError(t, run("editor-nvim.stop-root", map[string]any{"root": wt, "force": true}))
	testutil.Eventually(t, func() bool { return slices.Equal([]string{e.sessionID}, e.running(t)) }, 5*time.Second)
	assert.Equal(t, pid, eval[int](t, dial(t, e.sock), "getpid()"))
}

func TestStopRootRefusesUnsavedBufferOfAnotherEditor(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{})
	v := dial(t, e.sock)
	require.NoError(t, v.Command("edit "+filepath.Join(wt, "a.go")))
	require.NoError(t, v.Command("normal! ix"))

	err := e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.stop-root", "workspaceId": e.workspaceID, "args": map[string]any{"root": wt}}, nil)

	require.ErrorContains(t, err, "unsaved buffers: .worktrees/feat/a.go")
}

func TestUnsavedListsModifiedBuffersWithoutStopping(t *testing.T) {
	e := startEditor(t)
	path := e.file(t, "a.go")
	require.NoError(t, e.open(t, path, 1))
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "expand('%:p')") == path }, 5*time.Second)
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

func TestStopRootBlocksStartUntilReleased(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{})
	feat := e.scratch(t, wt)
	run := func(id string, args any) error {
		return e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": e.workspaceID, "args": args}, nil)
	}

	require.NoError(t, run("editor-nvim.stop-root", map[string]any{"root": wt}))
	testutil.Eventually(t, func() bool { return slices.Equal([]string{e.sessionID}, e.running(t)) }, 5*time.Second)
	require.ErrorContains(t, e.open(t, filepath.Join(wt, "a.go"), 1), "the worktree is being removed")
	assert.Equal(t, []string{e.sessionID}, e.running(t))

	require.NoError(t, run("editor-nvim.release-root", map[string]any{"root": wt}))
	e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool {
		id, _ := n.Props["sessionId"].(string)
		return n.Type == "surface" && id != "" && id != feat.ID && e.h.GetSession(t, id).Cwd == wt
	})
}

func TestSecondFolderHasOwnNvim(t *testing.T) {
	e := startEditorIn(t, setup{second: true})
	pid := eval[int](t, dial(t, e.sock), "getpid()")
	path := filepath.Join(e.repo2, "b.go")
	require.NoError(t, os.WriteFile(path, []byte("b\n"), 0o600))
	require.NoError(t, e.open(t, path, 1))
	v := dial(t, listenSocket(e.scratch(t, e.repo2)))
	testutil.Eventually(t, func() bool { return eval[string](t, v, "expand('%:p')") == path }, 5*time.Second)
	require.NoError(t, v.Command("normal! ix"))
	require.NoError(t, v.Command("normal! V\x1b"))
	unsaved := func(root string) []string {
		var names []string
		e.run(t, "unsaved", map[string]string{"root": root}, &names)
		return names
	}
	assert.Empty(t, unsaved(e.repo))
	assert.Len(t, unsaved(e.repo2), 1)
	var sel struct {
		Path string `json:"path"`
	}
	e.run(t, "selection", nil, &sel)
	assert.Equal(t, path, sel.Path)
	assert.Equal(t, pid, eval[int](t, dial(t, e.sock), "getpid()"))
}

func TestSecondFolderWorktreeGetsOwnNvim(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	e := startEditorIn(t, setup{second: true})
	require.NoError(t, os.WriteFile(filepath.Join(e.repo2, "b.go"), []byte("b\n"), 0o600))
	wt := addWorktree(t, e.repo2)
	feat := e.scratch(t, wt)
	assert.Equal(t, wt, eval[string](t, dial(t, listenSocket(feat)), "getcwd()"))
	assert.ElementsMatch(t, []string{e.sessionID, feat.ID}, e.running(t))
}

func TestStatusBranchFollowsInPlaceSwitch(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{})
	require.NoError(t, dial(t, listenSocket(e.scratch(t, wt))).Command("set laststatus=0"))
	e.h.WaitSlot(t, e.workspaceID, statusSlot, func(n sdui.Node) bool { return hasText(n, "feat") })
	gitIn(t, wt, "switch", "-q", "-c", "other")
	testutil.Repeat(t, func() { gitIn(t, wt, "symbolic-ref", "HEAD", "refs/heads/other") }, func() bool {
		_, ok := e.h.SlotNode(t, e.workspaceID, statusSlot, func(n sdui.Node) bool { return hasText(n, "other") })
		return ok
	}, 15*time.Second)
}

func startWorktreeEditor(t *testing.T, s setup) (*editor, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	e := startEditorIn(t, s)
	e.file(t, "a.go")
	return e, addWorktree(t, e.top)
}

func addWorktree(t *testing.T, top string) string {
	t.Helper()
	gitIn(t, top, "init", "-q")
	gitIn(t, top, "add", ".")
	gitIn(t, top, "commit", "-qm", "init")
	gitIn(t, top, "worktree", "add", "-q", filepath.Join(top, ".worktrees", "feat"), "-b", "feat")
	var trees []string
	for line := range strings.Lines(gitIn(t, top, "worktree", "list", "--porcelain")) {
		if tree, ok := strings.CutPrefix(strings.TrimSpace(line), "worktree "); ok {
			trees = append(trees, tree)
		}
	}
	require.Len(t, trees, 2)
	return trees[1]
}

type instance struct {
	Root    string `json:"root"`
	Session string `json:"session"`
	State   string `json:"state"`
}

func (e *editor) waitClosed(t *testing.T) {
	t.Helper()
	want := map[string]string{"workspace": e.workspaceID, "root": e.repo, "activity": "editor-nvim:" + e.repo}
	testutil.WaitEvents(t, e.h.Bus, "editor-nvim.closed", func(ev []bus.Event) bool {
		var got map[string]string
		return len(ev) == 1 && json.Unmarshal(ev[0].Payload, &got) == nil && maps.Equal(want, got)
	})
}

func (e *editor) instances(t *testing.T) []instance {
	t.Helper()
	var list []instance
	e.run(t, "instances", nil, &list)
	return list
}

func (e *editor) scratch(t *testing.T, root string) session.Session {
	t.Helper()
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": e.workspaceID, "scratchRoot": root}, nil))
	want := cmp.Or(root, e.repo)
	e.run(t, "start", map[string]string{"root": want}, nil)
	main := e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool {
		id, _ := n.Props["sessionId"].(string)
		return n.Type == "surface" && id != "" && e.h.GetSession(t, id).Cwd == want
	})
	return e.h.GetSession(t, main.Props["sessionId"].(string))
}

func (e *editor) sessionAt(t *testing.T, root string) session.Session {
	t.Helper()
	list := e.instances(t)
	i := slices.IndexFunc(list, func(in instance) bool { return in.Root == root })
	require.GreaterOrEqual(t, i, 0, "no nvim in %s: %v", root, list)
	return e.h.GetSession(t, list[i].Session)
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
	e.run(t, "start", nil, nil)
	main := h.WaitSlot(t, p.ID, mainSlot, func(n sdui.Node) bool { return n.Type == "surface" })
	h.WaitSlot(t, p.ID, statusSlot, func(n sdui.Node) bool { return n.Type == "stack" })
	e.sessionID = main.Props["sessionId"].(string)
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

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
	return string(out)
}

func (e *editor) open(t *testing.T, path string, line int) error {
	t.Helper()
	return e.openAt(t, path, line, 0)
}

func (e *editor) openAt(t *testing.T, path string, line, col int) error {
	t.Helper()
	args := map[string]any{"path": path, "line": line, "col": col}
	return e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.open", "workspaceId": e.workspaceID, "args": args}, nil)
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

func listenSocket(s session.Session) string {
	return s.Command[len(s.Command)-1]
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

func drain(c *rpc.Client) {
	for {
		select {
		case <-c.Notifications():
		default:
			return
		}
	}
}

func nextFocus(c *rpc.Client, wait time.Duration) (rpc.Notification, bool) {
	deadline := time.After(testutil.Timeout(wait))
	for {
		select {
		case n := <-c.Notifications():
			if n.Method == "ui.focus" {
				return n, true
			}
		case <-deadline:
			return rpc.Notification{}, false
		}
	}
}

func hasBadge(n sdui.Node, sub string) bool {
	if text, _ := n.Props["text"].(string); n.Type == "badge" && strings.Contains(text, sub) {
		return true
	}
	return slices.ContainsFunc(n.Children, func(c sdui.Node) bool { return hasBadge(c, sub) })
}

func hasNode(n sdui.Node, id string) bool {
	_, ok := nodeByID(n, id)
	return ok
}

func nodeByID(n sdui.Node, id string) (sdui.Node, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if got, ok := nodeByID(c, id); ok {
			return got, true
		}
	}
	return sdui.Node{}, false
}

func hasText(n sdui.Node, text string) bool {
	if s, _ := n.Props["text"].(string); (n.Type == "text" || n.Type == "empty") && s == text {
		return true
	}
	return slices.ContainsFunc(n.Children, func(c sdui.Node) bool { return hasText(c, text) })
}

func TestLaunchSetsAppNameAndDistro(t *testing.T) {
	system, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("nvim not in PATH")
	}
	res := t.TempDir()
	bundled := filepath.Join(res, "nvim", "bin", "nvim")
	tools := filepath.Join(res, "tools")
	distroInit := filepath.Join(res, "nvim-distro", "init.lua")
	require.NoError(t, os.MkdirAll(filepath.Dir(bundled), 0o700))
	require.NoError(t, os.Symlink(system, bundled))
	require.NoError(t, os.Mkdir(tools, 0o700))
	require.NoError(t, os.MkdirAll(filepath.Dir(distroInit), 0o700))
	require.NoError(t, os.WriteFile(distroInit, []byte("vim.g.distro = 1"), 0o600))
	terminfo := filepath.Join(res, "terminfo")
	require.NoError(t, os.MkdirAll(filepath.Join(terminfo, "78"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(terminfo, "78", "xterm-ghostty"), nil, 0o600))
	t.Setenv("CLUBMATE_RESOURCES", res)
	t.Setenv("VIMRUNTIME", "/nonexistent")
	t.Setenv("NVIM_APPNAME", "elsewhere")
	e := startEditor(t)
	cmd := e.h.GetSession(t, e.sessionID).Command
	assert.Equal(t, []string{bundled, "-u", distroInit}, cmd[:3])
	assert.Equal(t, []string{"--listen", e.sock}, cmd[len(cmd)-2:])
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool { return eval[int](t, v, "v:vim_did_enter") == 1 }, 5*time.Second)
	assert.Equal(t, 1, eval[int](t, v, "g:distro"))
	assert.False(t, strings.HasPrefix(eval[string](t, v, "$VIMRUNTIME"), "/nonexistent"))
	assert.Equal(t, "clubmate-dev", eval[string](t, v, "$NVIM_APPNAME"))
	assert.True(t, strings.HasSuffix(eval[string](t, v, "$PATH"), ":"+tools))
	assert.Equal(t, []string{"xterm-ghostty", terminfo, "truecolor"}, eval[[]string](t, v, "[$TERM, $TERMINFO, $COLORTERM]"))
}

func TestBundledFallsBackToPath(t *testing.T) {
	res := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(res, "nvim-distro"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(res, "nvim-distro", "init.lua"), nil, 0o600))
	t.Setenv("CLUBMATE_RESOURCES", res)
	e := startEditor(t)
	want, err := exec.LookPath("nvim")
	require.NoError(t, err)
	cmd := e.h.GetSession(t, e.sessionID).Command
	assert.Equal(t, want, cmd[0])
	assert.NotContains(t, cmd, "-u")
}

func TestThemeFileWrittenAndPushed(t *testing.T) {
	e := startEditor(t)
	v := dial(t, e.sock)
	require.NoError(t, v.ExecLua(`package.loaded["clubmate.theme"] = { apply = function(t) vim.g.got = vim.list_extend(vim.g.got or {}, { t.name }) end }`, nil))
	bad := themePayload("Bad", 15)
	good := themePayload("Dracula", 16)
	e.publish(t, "theme.changed", bad)
	e.publish(t, "theme.changed", good)
	testutil.Eventually(t, func() bool { return len(eval[[]string](t, v, "get(g:, 'got', [])")) > 0 }, 5*time.Second)
	assert.Equal(t, []string{"Dracula"}, eval[[]string](t, v, "g:got"))
	got, err := os.ReadFile(e.themeFile())
	require.NoError(t, err)
	assert.JSONEq(t, good, string(got))
}

func TestThemePublishedBeforeStartIsWritten(t *testing.T) {
	theme := themePayload("Catppuccin Mocha", 16)
	e := startEditorIn(t, setup{theme: theme})
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(e.themeFile())
		return err == nil
	}, 5*time.Second)
	got, err := os.ReadFile(e.themeFile())
	require.NoError(t, err)
	assert.JSONEq(t, theme, string(got))
}

func TestThemeAppliedOnAttach(t *testing.T) {
	e := startEditorIn(t, setup{
		theme:   themePayload("Catppuccin Mocha", 16),
		initLua: `package.loaded["clubmate.theme"] = { apply = function(t) vim.g.applied = t.name end }`,
	})
	v := dial(t, e.sock)
	testutil.Eventually(t, func() bool { return eval[string](t, v, "get(g:, 'applied', '')") == "Catppuccin Mocha" }, 5*time.Second)
}

func TestLaunchPassesThemeFile(t *testing.T) {
	e := startEditor(t)
	assert.Empty(t, eval[string](t, dial(t, e.sock), "$CLUBMATE_THEME_FILE"))
	e.publish(t, "theme.changed", themePayload("Dracula", 16))
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(e.themeFile())
		return err == nil
	}, 5*time.Second)
	e.run(t, "restart", nil, nil)
	main := e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool {
		return n.Type == "surface" && n.Props["sessionId"] != e.sessionID
	})
	cmd := e.h.GetSession(t, main.Props["sessionId"].(string)).Command
	assert.Equal(t, e.themeFile(), eval[string](t, dial(t, cmd[len(cmd)-1]), "$CLUBMATE_THEME_FILE"))
}

func themePayload(name string, colors int) string {
	palette, _ := json.Marshal(slices.Repeat([]string{"#112233"}, colors))
	return `{"name":"` + name + `","dark":true,"background":"#1f1f28","foreground":"#dcd7ba","palette":` + string(palette) + `}`
}

func (e *editor) publish(t *testing.T, topic, payload string) {
	t.Helper()
	_, err := e.h.Bus.Publish(t.Context(), topic, "test", json.RawMessage(payload))
	require.NoError(t, err)
}

func (e *editor) themeFile() string {
	return filepath.Join(e.h.Dirs.PluginState("editor-nvim"), "theme.json")
}

func TestImportStartsAgentSession(t *testing.T) {
	home := importHome(t)
	res := t.TempDir()
	t.Setenv("CLUBMATE_RESOURCES", res)
	e := startEditorIn(t, setup{plugins: []string{fakeAgents(t)}})
	waitAgents(t, e)
	c := e.h.Client(t)
	drain(c)
	e.run(t, "import-config", nil, nil)
	calls := agentCalls(t, e, 1)
	require.Len(t, calls, 1)
	assert.Equal(t, "Import nvim config", calls[0].Title)
	assert.Contains(t, calls[0].Prompt, filepath.Join(home, ".config", "nvim"))
	assert.Contains(t, calls[0].Prompt, filepath.Join(home, ".config", "clubmate-dev"))
	assert.Contains(t, calls[0].Prompt, filepath.Join(res, "nvim-distro", "skill", "SKILL.md"))
	n, ok := nextFocus(c, 5*time.Second)
	require.True(t, ok, "no ui.focus notification")
	var focus struct {
		Section string `json:"section"`
	}
	require.NoError(t, json.Unmarshal(n.Params, &focus))
	assert.Equal(t, "agents", focus.Section)
}

func TestImportRefused(t *testing.T) {
	home := importHome(t)
	e := startEditorIn(t, setup{plugins: []string{fakeAgents(t)}})
	require.NoError(t, os.RemoveAll(filepath.Join(home, ".config", "nvim")))
	err := e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "editor-nvim.import-config", "workspaceId": e.workspaceID}, nil)
	assert.ErrorContains(t, err, "no ~/.config/nvim to import")
	testutil.Never(t, func() bool { return len(agentCalls(t, e, 0)) > 0 }, 250*time.Millisecond)
}

func TestImportAskedOnceWhenNvimOnScreen(t *testing.T) {
	importHome(t)
	distroWith(t, `package.loaded["clubmate.import"] = { offer = function() vim.g.offered = (vim.g.offered or 0) + 1 end }`)
	e := startEditor(t)
	v := dial(t, e.sock)
	offered := func() int { return eval[int](t, v, "get(g:, 'offered', 0)") }

	e.shown(t, false)
	testutil.Never(t, func() bool { return offered() > 0 }, 500*time.Millisecond)
	e.shown(t, true)
	testutil.Eventually(t, func() bool { return offered() == 1 }, 5*time.Second)
	assert.Equal(t, "declined", e.importState(t))

	require.NoError(t, e.h.Sup.Restart("editor-nvim"))
	testutil.WaitEvents(t, e.h.Bus, "editor-nvim.ready", func(ev []bus.Event) bool { return len(ev) == 2 })
	testutil.Never(t, func() bool { return offered() > 1 }, time.Second)
	require.NoError(t, e.h.KV.Delete(t.Context(), "editor-nvim", "nvimImport"))
	e.shown(t, false)
	e.shown(t, true)
	testutil.Eventually(t, func() bool { return offered() == 2 }, 5*time.Second)
}

func TestImportOfferWaitsForStart(t *testing.T) {
	importHome(t)
	distroWith(t, `package.loaded["clubmate.import"] = { offer = function() end }`)
	e := startEditorIn(t, setup{idle: true})
	e.h.WaitSlot(t, e.workspaceID, mainSlot, func(n sdui.Node) bool { return hasText(n, "nvim is not running") })

	e.shown(t, true)
	testutil.Never(t, func() bool { return len(e.running(t)) > 0 || e.importState(t) != "" }, time.Second)

	e.run(t, "start", nil, nil)
	testutil.Eventually(t, func() bool { return e.importState(t) == "declined" }, 5*time.Second)
}

func TestImportEventStartsSession(t *testing.T) {
	importHome(t)
	distroWith(t, `package.loaded["clubmate.import"] = { offer = function() vim.schedule(function() vim.rpcnotify(require("clubmate").chan, "clubmate", { event = "import" }) end) end }`)
	e := startEditorIn(t, setup{plugins: []string{fakeAgents(t)}})
	e.shown(t, true)
	require.Len(t, agentCalls(t, e, 1), 1)
	testutil.Eventually(t, func() bool { return e.importState(t) == "imported" }, 5*time.Second)
}

func (e *editor) shown(t *testing.T, nvim bool) {
	t.Helper()
	onScreen := []string{"page:agents"}
	if nvim {
		onScreen = []string{"nvim:" + e.repo}
	}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": e.workspaceID, "onScreen": onScreen}, nil))
}

func (e *editor) importState(t *testing.T) string {
	t.Helper()
	raw, _, err := e.h.KV.Get(t.Context(), "editor-nvim", "nvimImport")
	require.NoError(t, err)
	var state string
	_ = json.Unmarshal(raw, &state)
	return state
}

func TestDocOpenEventCallsDocsOpen(t *testing.T) {
	e := startEditorIn(t, setup{plugins: []string{fakeDocs(t)}})
	v := dial(t, e.sock)
	require.NoError(t, v.ExecLua(`vim.rpcnotify(require("clubmate").chan, "clubmate", { event = "docOpen", file = "/r/a.md" })`, nil))
	calls := echoCalls[docsOpen](t, e, "docs.open", 1)
	require.Len(t, calls, 1)
	assert.Equal(t, "/r/a.md", calls[0].Path)
}

func TestDocOpenFailureShowsInStatus(t *testing.T) {
	e := startEditor(t)
	v := dial(t, e.sock)
	require.NoError(t, v.ExecLua(`vim.rpcnotify(require("clubmate").chan, "clubmate", { event = "docOpen", file = "/r/a.md" })`, nil))
	e.h.WaitSlot(t, e.workspaceID, statusSlot, func(n sdui.Node) bool { return hasBadge(n, "open failed") })
}

type docsOpen struct {
	Path string `json:"path"`
}

func fakeDocs(t *testing.T) string {
	t.Helper()
	return testutil.EchoPluginDirAs(t, `{"id":"docs","name":"Docs","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"docs.open","title":"Open Doc","hidden":true}]}}`)
}

type agentsNew struct {
	Prompt string `json:"prompt"`
	Title  string `json:"title"`
}

func importHome(t *testing.T) string {
	t.Helper()
	for _, key := range []string{"GOPATH", "GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", key).Output()
		require.NoError(t, err)
		t.Setenv(key, strings.TrimSpace(string(out)))
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".config", "nvim"), 0o700))
	t.Setenv("HOME", home)
	return home
}

func distroWith(t *testing.T, initLua string) {
	t.Helper()
	system, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("nvim not in PATH")
	}
	res := t.TempDir()
	bundled := filepath.Join(res, "nvim", "bin", "nvim")
	require.NoError(t, os.MkdirAll(filepath.Dir(bundled), 0o700))
	require.NoError(t, os.Symlink(system, bundled))
	require.NoError(t, os.MkdirAll(filepath.Join(res, "nvim-distro"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(res, "nvim-distro", "init.lua"), []byte(initLua), 0o600))
	t.Setenv("CLUBMATE_RESOURCES", res)
}

func fakeAgents(t *testing.T) string {
	t.Helper()
	return testutil.EchoPluginDirAs(t, `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"agents","title":"Agents","icon":"sparkles","order":25}],"commands":[{"id":"agents.new","title":"New Agent Session","hidden":true}]},"echoResults":{"agents.new":{"session":"agt_1","worktree":"/x"}}}`)
}

func waitAgents(t *testing.T, e *editor) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		_, ok := e.h.Sup.Conn("agents")
		return ok
	}, 10*time.Second)
}

func fakeAgentsWith(t *testing.T, worktree string) string {
	t.Helper()
	sessions, err := json.Marshal([]map[string]string{{"id": "agt_1", "worktree": worktree, "title": "Coder"}})
	require.NoError(t, err)
	return testutil.EchoPluginDirAs(t, `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"agents","title":"Agents","icon":"sparkles","order":25}],"commands":[{"id":"agents.sessions","title":"Sessions","hidden":true,"agent":true},{"id":"agents.offer","title":"Offer","hidden":true}]},"echoResults":{"agents.offer":{"offer":"of-1"},"agents.sessions":`+string(sessions)+`}}`)
}

func agentCalls(t *testing.T, e *editor, n int) []agentsNew {
	t.Helper()
	return echoCalls[agentsNew](t, e, "agents.new", n)
}

func echoCalls[T any](t *testing.T, e *editor, id string, n int) []T {
	t.Helper()
	var out []T
	testutil.WaitEvents(t, e.h.Bus, "echo.command", func(events []bus.Event) bool {
		out = nil
		for _, ev := range events {
			var call struct {
				ID   string `json:"id"`
				Args T      `json:"args"`
			}
			require.NoError(t, json.Unmarshal(ev.Payload, &call))
			if call.ID == id {
				out = append(out, call.Args)
			}
		}
		return len(out) >= n
	})
	return out
}

func TestNvimActivityPerWorktree(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{idle: true})

	e.run(t, "start", map[string]string{"root": wt}, nil)

	e.h.WaitActivities(t, e.workspaceID, "editor-nvim", restartWait, func(l []contract.Activity) bool {
		main, _ := testutil.FindActivity(l, "editor-nvim:"+e.repo)
		feat, _ := testutil.FindActivity(l, "editor-nvim:"+wt)
		return len(l) == 2 && main.State == contract.StateNotStarted && feat.State == contract.StateRunning &&
			feat.Kind == contract.ActivityNvim && feat.Root == wt && feat.Title == "feat"
	})
}

func TestSuggestNvimOfRootStartedOrNot(t *testing.T) {
	e, wt := startWorktreeEditor(t, setup{idle: true})
	listed := func(root string) {
		e.h.WaitActivities(t, e.workspaceID, "editor-nvim", restartWait, func(l []contract.Activity) bool {
			_, ok := testutil.FindActivity(l, "editor-nvim:"+root)
			return ok
		})
	}
	suggest := func(root string) []string {
		var got map[string][]string
		require.NoError(t, e.h.Client(t).Call(t.Context(), "activities.suggest", map[string]any{"workspace": e.workspaceID, "root": root}, &got))
		return got["suggested"]
	}
	suggest(wt)
	listed(wt)
	assert.Equal(t, []string{"editor-nvim:" + wt}, suggest(wt))

	late := filepath.Join(filepath.Dir(wt), "late")
	gitIn(t, e.top, "worktree", "add", "-q", late, "-b", "late")
	suggest(late)
	listed(late)

	assert.Equal(t, []string{"editor-nvim:" + late}, suggest(late))
}
