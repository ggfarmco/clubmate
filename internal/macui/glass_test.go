package macui_test

import "testing"

func TestPanesAreCardsOnTheGlassWithAGap(t *testing.T) {
	in := start(t, "macui-glass", "")
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new")
	other := in.added(before)
	before = in.sessions()
	in.cm("command", "run", "agents.new")
	shown := in.added(before)
	in.focusIn(shown.ID)
	in.focusPlugin("agents", "agents.sidebar")
	in.treeCursorTo("sessions#" + other.ID)
	in.key("opt+return")
	in.eventually("the split holds the other session", func() bool { return in.splitHolds("session:" + other.ID) })

	in.eventually("at 1280 pt the cards keep 8 pt from the window edges", func() bool {
		w := in.snapshotAt("1280x800").main()
		header, split := w.node("sidebar.header"), w.node("split")
		return header != nil && split != nil && header.Frame.X == 8 && header.Frame.Y == 8 && split.Frame.X+split.Frame.Width == 1280-8
	})
	in.eventually("under 1000 pt the split fills the window with no gap", func() bool {
		split := in.snapshotAt("800x800").main().node("split")
		return split != nil && split.Frame.X == 0 && split.Frame.Width == 800
	})
}
