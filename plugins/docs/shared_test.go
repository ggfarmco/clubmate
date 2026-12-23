package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func TestADocumentOfASharedBoardStaysInItsBoard(t *testing.T) {
	e := newEnv(t)
	e.d.shared = realDir(t)
	paper := func(rel string) string {
		path := filepath.Join(e.d.shared, rel)
		write(t, path, "# A plan\n\n[next](../t2/b.md)\n")
		return path
	}
	a, b := paper("srv/fb_1/t1/a.md"), paper("srv/fb_1/t2/b.md")
	stranger, own := paper("srv/fb_2/t1/c.md"), e.doc("own.md", "# Own")
	open := func(cmd pluginsdk.CommandRun, args map[string]any) error {
		cmd.ID, cmd.Args = "docs.open", e.args(args)
		_, err := e.run(cmd)
		return err
	}
	from := func(path string) map[string]any { return map[string]any{"path": path, "from": "Nori’s board"} }

	for _, cmd := range []pluginsdk.CommandRun{{}, {Via: "agents"}, {Agent: true}, {Via: "factory", Agent: true}, {Via: "factory", Caller: "agt_1"}} {
		require.ErrorIs(t, open(cmd, from(a)), errFromArg)
		require.ErrorIs(t, open(cmd, map[string]any{"path": a}), errNotInWorkspace)
	}
	_, err := e.run(pluginsdk.CommandRun{ID: "docs.read", Args: e.args(map[string]any{"path": a})})
	require.ErrorIs(t, err, errNotInWorkspace)
	require.ErrorIs(t, open(pluginsdk.CommandRun{Via: "factory"}, from(own)), errNotInWorkspace)
	require.ErrorIs(t, open(pluginsdk.CommandRun{Via: "factory"}, from(filepath.Join(e.d.shared, "srv", "x.md"))), errNotInWorkspace)

	require.NoError(t, open(pluginsdk.CommandRun{Via: "factory"}, from(a)))
	e.assertDoc(a, 1, false)
	header := func() any {
		return find(e.core.last(), func(n sdui.Node) bool { return n.Type == "header" }).Props["meta"]
	}
	assert.Equal(t, "From Nori’s board", header())
	offline := func() any {
		return find(e.core.last(), func(n sdui.Node) bool { return n.Type == "document" }).Props["offline"]
	}
	assert.Equal(t, true, offline())
	send := func(action, path string) error {
		_, err := e.d.uiEvent(t.Context(), e.h, pluginsdk.UIEvent{WorkspaceID: "ws", Slot: popupSlot, Action: action, Value: []byte(`"` + path + `"`)})
		return err
	}
	require.ErrorIs(t, send("openDoc", own), errNotInWorkspace)
	require.ErrorIs(t, send("openDoc", stranger), errNotInWorkspace)
	require.ErrorIs(t, send("openFile", a), errNotInWorkspace)
	require.NoError(t, send("openDoc", b))
	e.assertDoc(b, 1, true)
	require.NoError(t, send("back", ""))
	e.assertDoc(a, 1, false)
	assert.Equal(t, "From Nori’s board", header())
	for _, p := range e.core.published {
		assert.NotEqual(t, shownTopic, p.Topic, "⌘K keeps no document of another person's board")
	}

	e.open(own)
	assert.Nil(t, header())
	assert.Nil(t, offline())
	require.ErrorIs(t, send("openDoc", a), errNotInWorkspace)
}
