package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/shortcuttest"
)

func findNode(n sdui.Node, id string) (sdui.Node, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if found, ok := findNode(c, id); ok {
			return found, true
		}
	}
	return sdui.Node{}, false
}

func TestImageOpensOnlyInsideTheRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.png"), nil, 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "b.png")))
	_, err := insideRoot(root, filepath.Join(root, "a.png"))
	assert.NoError(t, err)
	_, err = insideRoot(root, filepath.Join(root, "b.png"))
	assert.ErrorIs(t, err, errNotInRoot)
	_, err = insideRoot("", filepath.Join(root, "a.png"))
	assert.ErrorIs(t, err, errNotInRoot)
}

func TestOwnerHistoryFallsBack(t *testing.T) {
	created := time.Date(2026, 11, 2, 14, 10, 0, 0, time.UTC)
	old := Task{CreatedAt: created, Status: statusInProgress, ClaimedBy: "agt_b", LastClaimedBy: "agt_a"}
	assert.Equal(t, []OwnerMove{{Owner: userOwner, At: created, Why: whyCreated}, {Owner: "agt_a", Why: whyClaimed}, {Owner: "agt_b", Why: whyClaimed}}, ownerHistory(old))
	released := Task{CreatedAt: created, Status: statusTodo, LastClaimedBy: "agt_a"}
	assert.Equal(t, []OwnerMove{{Owner: userOwner, At: created, Why: whyCreated}, {Owner: "agt_a", Why: whyClaimed}, {Owner: userOwner, Why: whyReleased}}, ownerHistory(released))
}

func TestMainDeleteConfirms(t *testing.T) {
	del, ok := findNode(mainView(&Task{ID: 7, Title: "a", Status: statusDone, Priority: priorityNormal}, detail{hasTasks: true}), "delete")
	require.True(t, ok)
	assert.Equal(t, "Delete task #7?", del.Props["confirm"])
	assert.Equal(t, sdui.VariantGhost, del.Props["variant"])
}

func TestMainFormAutosaves(t *testing.T) {
	main := mainView(&Task{ID: 7, Title: "a", Status: statusTodo, Priority: priorityNormal, Note: "half done"}, detail{hasTasks: true})
	form, ok := findNode(main, "edit")
	require.True(t, ok)
	assert.Equal(t, true, form.Props["autosave"])
	assert.Equal(t, "save.7", form.Props["action"])
	header, _ := findNode(form, "heading")
	assert.Equal(t, "#7 · saved", header.Props["meta"])
	note, ok := findNode(form, noteField)
	require.True(t, ok)
	assert.Equal(t, "half done", note.Props["value"])
	var labels []string
	for _, row := range form.Children[1:] {
		if row.Type == "stack" {
			labels = append(labels, row.Children[0].Props["text"].(string))
		}
	}
	assert.Equal(t, []string{"Status", "Priority", "Tags", "Owner", "Note", "Description"}, labels)
	status, _ := findNode(form, "status")
	priority, _ := findNode(form, "priority")
	assert.Equal(t, "s", status.Props["shortcut"])
	assert.Equal(t, "p", priority.Props["shortcut"])
	_, ok = findNode(main, ownersNode)
	assert.False(t, ok, "one move draws no Owners lane")
	errs := mainView(&Task{ID: 7, Title: "a", Status: statusTodo}, detail{hasTasks: true, errs: map[string]string{tagsField: "Bad tag"}})
	header, _ = findNode(errs, "heading")
	assert.Equal(t, "#7 · not saved", header.Props["meta"])
}

func TestViewShortcutsDeclared(t *testing.T) {
	shortcuttest.RequireDeclared(t, mainView(&Task{ID: 1, Title: "a", Status: statusTodo, Priority: priorityNormal}, detail{hasTasks: true}))
}

func TestDropRefsStayInsideTheWorktree(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "design"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "design", "board.png"), nil, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), nil, 0o644))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "link")))

	refs, err := dropRefs(root, []string{filepath.Join(root, "design", "board.png")})
	require.NoError(t, err)
	assert.Equal(t, []string{"design/board.png"}, refs)
	for _, bad := range []string{filepath.Join(outside, "secret"), filepath.Join(root, "link"), filepath.Join(root, "design")} {
		_, err := dropRefs(root, []string{bad})
		assert.ErrorIs(t, err, errNotInRoot, bad)
	}
}

func TestNoteVersionIgnoresARenderBetweenOwnSaves(t *testing.T) {
	b, w := &backlog{}, &workspaceUI{}
	ver := b.noteShown(w, 1, "")
	require.True(t, b.noteToSave(w, 1, ver, "a"))
	require.True(t, b.noteToSave(w, 1, ver, "ab"))
	assert.Equal(t, ver, b.noteShown(w, 1, "a"), "a render that read the store between two own saves")
	assert.Equal(t, ver, b.noteShown(w, 1, "ab"))
	assert.Equal(t, ver+1, b.noteShown(w, 1, "a"), "once a render confirmed the last save, an agent writing an older own text is a change")
}

func TestSidebarStaysUnderNodeLimitAndKeepsSelected(t *testing.T) {
	tasks := make([]Task, 0, 2000)
	for i := range 2000 {
		tasks = append(tasks, Task{ID: i + 1, Title: "Task", Status: []string{statusTodo, statusDone}[i%2], Priority: priorityNormal, ClaimedBy: "agt_a"})
	}
	side := sidebarView(tasks, "2000", nil, map[string]int{statusTodo: 9}, 0, "", "task", false)
	require.NoError(t, isdui.Validate(side))
	tree, ok := findNode(side, "tasks")
	require.True(t, ok)
	items := tree.Props["items"].([]sdui.TreeItem)
	require.Len(t, items, 2)
	assert.Equal(t, "1000", items[0].Detail)
	assert.Equal(t, "1000", items[1].Detail)
	assert.True(t, slices.ContainsFunc(items[1].Children, func(c sdui.TreeItem) bool { return c.ID == "2000" }))
}

func TestABurstOfAgentEventsRendersTwiceAndShowsTheLastState(t *testing.T) {
	var turns, reads atomic.Int64
	var shown, handled atomic.Bool
	initialised, release := make(chan struct{}), make(chan struct{})
	core := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		switch req.Method {
		case "storage.list":
			return map[string]any{"keys": []string{taskKey("ws_1", 1)}}, nil
		case "storage.get":
			return map[string]any{"found": strings.Contains(string(*req.Params), taskKey("ws_1", 1)), "value": Task{ID: 1, Title: "a", Status: statusInProgress, ClaimedBy: "agt_x"}}, nil
		case "storage.deletePrefix":
			handled.Store(true)
		case "command.run":
			if !strings.Contains(string(*req.Params), "agents.sessions") {
				return nil, nil
			}
			turn := turns.Load()
			if reads.Add(1) == 1 {
				<-release
			}
			return []map[string]any{{"id": "agt_x", "status": "running", "turns": turn}}, nil
		case "ui.render":
			shown.CompareAndSwap(false, strings.Contains(string(*req.Params), "turn 7"))
		}
		return nil, nil
	})
	coreSide, pluginSide := net.Pipe()
	conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), jsonrpc2.AsyncHandler(core))
	t.Cleanup(func() { conn.Close() })
	b := &backlog{store: &store{}, ui: map[string]*workspaceUI{}, present: map[string]bool{}}
	b.setPresent("ws_1", true)
	b.workspace("ws_1").selected = 1
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{BusEvent: b.busEvent, Init: func(ctx context.Context, h *pluginsdk.Host) error {
			defer close(initialised)
			return b.init(ctx, h)
		}})
	}()
	require.NoError(t, conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "backlog"}, nil))
	<-initialised
	send := func(topic, workspace, kind string) {
		require.NoError(t, conn.Notify(t.Context(), "bus.event", map[string]any{"subscription": "s", "event": map[string]any{"topic": topic, "payload": map[string]any{"workspace": workspace, "session": "agt_x", "kind": kind, "status": "running"}}}))
	}
	delivered := func() {
		handled.Store(false)
		send("workspace.deleted", "ws_2", "")
		testutil.Eventually(t, handled.Load, 5*time.Second)
	}

	send("agents.changed", "ws_1", "status")
	testutil.Eventually(t, func() bool { return reads.Load() == 1 }, 5*time.Second)
	turns.Store(7)
	for range 5 {
		send("agents.changed", "ws_1", "status")
	}
	delivered()
	close(release)
	testutil.Eventually(t, shown.Load, 5*time.Second)
	b.renders.Wait()
	assert.EqualValues(t, 2, reads.Load())

	send("agents.changed", "ws_1", "usage")
	send("agents.changed", "ws_1", "links")
	delivered()
	b.renders.Wait()
	assert.EqualValues(t, 2, reads.Load())
}
