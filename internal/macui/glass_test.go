package macui_test

import "testing"

func lightsOn(in *instance, size, header string, x float64) func() bool {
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

func TestPanesAreCardsOnTheGlassWithAGap(t *testing.T) {
	in := start(t, "macui-glass", "")
	lights := func(size, header string, x float64) func() bool { return lightsOn(in, size, header, x) }
	in.eventually("at 1280 pt the traffic lights sit inside the sidebar card, centred on its header", lights("1280x800", "sidebar.header", 9))
	in.eventually("under 1000 pt the traffic lights centre on the tab bar", lights("800x800", "tabs", 9))
	in.eventually("back at 1280 pt", lights("1280x800", "sidebar.header", 9))
	in.key("cmd+opt+\\")
	right := in.keysInPart()

	in.eventually("at 1280 pt the cards keep 8 pt from the window edges", func() bool {
		w := in.snapshotAt("1280x800").main()
		header, part := w.node("sidebar.header"), w.node(right)
		return header != nil && part != nil && header.Frame.X == 8 && header.Frame.Y == 8 && part.Frame.X+part.Frame.Width == 1280-8
	})
	in.eventually("under 1000 pt the part fills the window with no gap", func() bool {
		part := in.snapshotAt("800x800").main().node(right)
		return part != nil && part.Frame.X == 0 && part.Frame.Width == 800
	})
}

func TestLightsCentreOnTheTabBarWithALargeInterfaceFont(t *testing.T) {
	in := start(t, "macui-glass-font", "", "-interfaceFontSize", "<real>16</real>")
	in.eventually("the sidebar header grows with the interface font", func() bool {
		h := in.snapshotAt("1280x800").main().node("sidebar.header")
		return h != nil && h.Frame.Height == 43
	})
	in.focusPlugin("agents", "agents.sidebar")
	in.key("ctrl+cmd+s")
	in.eventually("with the sidebar hidden the traffic lights centre on the tab bar", lightsOn(in, "1280x800", "tabs", 9))
	in.pointer("click", "tabs/sidebar")
	in.eventually("in the open drawer the traffic lights centre on its header", func() bool {
		w := in.snapshotAt("1280x800").main()
		h, close := w.node("sidebar.header"), w.node("window.close")
		return h != nil && close != nil && close.Frame.Y+close.Frame.Height/2 == h.Frame.Y+h.Frame.Height/2
	})
}
