package rpc_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func TestWindowCallExtendsWithoutAPluginRender(t *testing.T) {
	h := testutil.NewHarness(t, plugin.WithEnv("ECHO_SCREEN=alpha.list", "ECHO_SCREEN_ROWS=100"))
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}],"screens":[{"id":"alpha.list"}]}`)))
	ws := h.CreateWorkspace(t, "demo").ID
	c := h.Client(t)
	sid := openScreen(t, c, ws)
	next := func() screenNote {
		note := nextScreenNote(t, c)
		require.NoError(t, c.Call(t.Context(), "ui.frame.ack", map[string]any{"subscription": sid, "rev": note.Frame.Rev}, nil))
		return note
	}
	extend := func() (more bool) {
		var got struct {
			More bool `json:"more"`
		}
		require.NoError(t, c.Call(t.Context(), "ui.window", map[string]any{"subscription": sid, "node": "log", "before": 30}, &got))
		return got.More
	}
	full := next()
	tree, err := sdui.IndexKeyed(full.Frame.Tree)
	require.NoError(t, err)
	assert.Len(t, tree.ChildIDs("log"), 60)

	assert.False(t, extend())
	patch := next()
	assert.Equal(t, []int64{full.Frame.Rev, full.Frame.Rev}, []int64{patch.Frame.Base, patch.Frame.Rev})
	tree, err = sdui.Apply(tree, patch.Frame.Ops)
	require.NoError(t, err)
	assert.Len(t, tree.ChildIDs("log"), 90)
	assert.NotContains(t, string(tree.JSON()), "showEarlier")

	assert.True(t, extend())
	tree, err = sdui.Apply(tree, next().Frame.Ops)
	require.NoError(t, err)
	assert.Len(t, tree.ChildIDs("log"), 100)
	assert.Contains(t, string(tree.JSON()), "showEarlier")

	testutil.WaitEvents(t, h.Bus, "echo.rendered", func(events []bus.Event) bool { return len(events) == 1 })
	testutil.Never(t, func() bool {
		events, err := h.Bus.Read(t.Context(), "echo.rendered", 0, 10)
		return err != nil || len(events) > 1
	}, 300*time.Millisecond)

	assert.ErrorIs(t, c.Call(t.Context(), "ui.window", map[string]any{"subscription": sid, "node": "other", "before": 1}, nil), rpc.ErrInvalidParams)
}
