package macui_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (w *window) screen() string {
	if p := w.node("screen.main"); p != nil {
		return p.Label
	}
	return ""
}

func (w *window) mainHasKeys() bool {
	p := w.node("screen.main")
	return p != nil && strings.Contains(p.Role, "focused")
}

func (w *window) surface() *element {
	main := w.node("screen.main")
	if main == nil {
		return nil
	}
	return w.find(func(e element) bool {
		return strings.HasPrefix(e.ID, "terminal-") && e.Frame.Width > 0 &&
			e.Frame.X >= main.Frame.X-1 && e.Frame.X+e.Frame.Width <= main.Frame.X+main.Frame.Width+1 &&
			e.Frame.Y >= main.Frame.Y-1 && e.Frame.Y+e.Frame.Height <= main.Frame.Y+main.Frame.Height+1
	})
}

func (in *instance) shows(activity string) bool {
	in.t.Helper()
	return in.snapshot().main().screen() == activity
}

func (in *instance) nvimHasKeys(root string) func() bool {
	return func() bool {
		s := in.snapshot()
		w := s.main()
		return w.screen() == "editor-nvim:"+root && w.mainHasKeys() && w.surface() != nil && s.key() != nil && s.key().Responder == "TerminalSurfaceView"
	}
}

func (in *instance) openTag(tag, shows string) {
	in.t.Helper()
	in.eventually(tag+" opens under the pointer", func() bool {
		if in.snapshot().main().has(shows) {
			return true
		}
		in.pointer("hover", tag)
		return in.snapshot().main().has(shows)
	})
}

func TestNvimListStartsAndSwitchesNvims(t *testing.T) {
	in := start(t, "macui-screens-two-nvims", "")
	one := in.worktree(in.repo, "one", "2026-11-03T10:00:00")
	two := in.worktree(in.repo, "two", "2026-11-03T11:00:00")

	in.pointer("click", "dock#editor-nvim")
	in.eventually("the list has both worktrees and no nvim starts", func() bool {
		w := in.snapshot().main()
		return w.has("worktrees#"+one) && w.has("worktrees#"+two) && w.screen() == "empty"
	})
	in.look("screens-neovim-empty-1280", "1280x800")
	surface := func(root string) string {
		in.pointer("click", "worktrees#"+root)
		in.eventually("the nvim of "+root+" has the keys", in.nvimHasKeys(root))
		return in.snapshot().main().surface().ID
	}
	first, second := surface(one), surface(two)

	assert.NotEqual(t, first, second)
	assert.Equal(t, first, surface(one), "the first nvim is the same one, not a new start")
	in.key("cmd+opt+left")
	in.eventually("the list has the keys at the nvim on screen", func() bool { return in.selected("worktrees#"+one) && !in.snapshot().main().mainHasKeys() })
	in.key("j")
	require.True(t, in.shows("editor-nvim:"+one), "j moves only the cursor")
	in.key("return")
	in.eventually("return picks the row", in.nvimHasKeys(two))
}
