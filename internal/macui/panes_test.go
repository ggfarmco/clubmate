package macui_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDragOnTheDividerResizesTheSidebar(t *testing.T) {
	in := start(t, "macui-drag", "")
	in.cm("agent", "spawn", "A session so the sidebar shows its search row")
	in.focusSection("agents", "agents.sidebar")
	in.eventually("the search row shows", func() bool { return in.snapshot().main().node("search") != nil })
	divider := func() float64 {
		n := in.snapshot().main().node("agents.sidebar/resize")
		require.NotNil(t, n)
		return n.Frame.X + n.Frame.Width/2
	}
	before := divider()
	in.pointer("drag", "agents.sidebar/resize", "worktree.pill")
	in.eventually("the sidebar shrinks from 248 to its 200 pt minimum", func() bool { return math.Abs(before-48-divider()) < 1 })
	in.eventually("the search row fits between the rail and the divider", func() bool {
		main := in.snapshot().main()
		edge, field, last := main.node("agents.sidebar/resize"), main.node("search"), main.node("worktree")
		if edge == nil || field == nil || last == nil {
			return false
		}
		center := edge.Frame.X + edge.Frame.Width/2
		return last.Frame.X+last.Frame.Width <= center && field.Frame.X >= center-201
	})
}
