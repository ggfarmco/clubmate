package macui_test

import "testing"

func TestPanesAreCardsOnTheGlassWithAGap(t *testing.T) {
	in := start(t, "macui-glass", "")
	lights := func(size, header string, x float64) func() bool {
		return func() bool {
			w := in.snapshotAt(size).main()
			h, close, zoom := w.node(header), w.node("window.close"), w.node("window.zoom")
			if h == nil || close == nil || zoom == nil {
				return false
			}
			mid := h.Frame.Y + h.Frame.Height/2
			return close.Frame.X == h.Frame.X+x && close.Frame.Y+close.Frame.Height/2 == mid && zoom.Frame.Y+zoom.Frame.Height/2 == mid
		}
	}
	in.eventually("at 1280 pt the traffic lights sit inside the sidebar card, centred on its header", lights("1280x800", "sidebar.header", 9))
	in.eventually("under 1000 pt the traffic lights centre on the flat header", lights("800x800", "pane.header", 9))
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
