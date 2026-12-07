package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func TestWikiPageViewsRender(t *testing.T) {
	e := newPluginEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.ws}, nil))
	require.NoError(t, e.run("wiki.write", "agt_1", map[string]any{"page": "a.md", "content": "# A\n\nalpha text\n", "summary": "add"}, nil))
	require.NoError(t, e.run("wiki.write", "agt_1", map[string]any{"page": "b.md", "content": "# B\n\nbeta text\n", "summary": "add"}, nil))
	has := func(text string) func(sdui.Node) bool {
		return func(n sdui.Node) bool {
			raw, err := json.Marshal(n)
			return err == nil && strings.Contains(string(raw), text)
		}
	}
	screen := func(pages ...string) {
		views := make([]string, len(pages))
		for i, p := range pages {
			views[i] = "wiki:page/app/" + p
		}
		require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": e.ws, "views": views}, nil))
	}

	screen("a.md", "b.md")

	e.h.WaitSlot(t, e.ws, "wiki.view/page/app/a.md", has("alpha text"))
	e.h.WaitSlot(t, e.ws, "wiki.view/page/app/b.md", has("beta text"))

	screen("a.md")

	testutil.Eventually(t, func() bool {
		_, ok := e.h.SlotNode(t, e.ws, "wiki.view/page/app/b.md", func(sdui.Node) bool { return true })
		return !ok
	}, 10*time.Second)
	e.h.WaitSlot(t, e.ws, "wiki.view/page/app/a.md", has("alpha text"))
}
