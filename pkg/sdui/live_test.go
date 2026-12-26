package sdui_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestAClientWithoutTheRightNeverGetsTheNode(t *testing.T) {
	cache := sdui.NewParseCache(16)
	row := func(id, right string) sdui.Node {
		return sdui.Node{Type: "text", ID: id, Right: right, Props: map[string]any{"text": id + "-text"}, On: map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: "go-" + id}}}
	}
	draw := func(rows ...sdui.Node) sdui.LiveScreen {
		raw, err := sdui.CompileScreen(sdui.Screen{Tree: sdui.Transcript("chat", rows...)}, sdui.AnyRoute, cache)
		require.NoError(t, err)
		sc, err := sdui.ReadLive(raw)
		require.NoError(t, err)
		return sc
	}
	view := sdui.View{Env: sdui.Env{Idiom: "phone", Width: "compact", Input: "touch"}, Rights: []string{"work.see"}}
	first := draw(row("open", ""), row("secret", "admin"))
	next := draw(row("open", ""), row("secret", "admin"), row("secret2", "admin"), row("open2", "work.see"))
	a := first.For(view, nil)
	b := next.For(view, a)
	ops, marks := b.Since(a)
	page, ok := b.Rows("chat", sdui.RowsAsk{IDs: []string{"secret", "open"}})
	require.True(t, ok)
	older, err := sdui.CompileRows(nil, []sdui.Node{row("secret3", "admin"), row("old", "")}, cache)
	require.NoError(t, err)
	for _, got := range []any{a.JSON(), b.JSON(), ops, marks, page.Rows, older.RowsFor(view)} {
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "secret")
	}
	assert.Equal(t, []string{"secret"}, page.Missing)
	rights, found := next.Tree.Action("secret", "go-secret")
	assert.True(t, found)
	assert.Equal(t, []string{"admin"}, rights)
	_, found = next.Tree.Action("open", "go-secret")
	assert.False(t, found, "a node runs only its own actions")
}
