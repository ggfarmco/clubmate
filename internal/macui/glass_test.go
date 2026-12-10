package macui_test

import "testing"

func lightsOn(w *window, header string, x float64) bool {
	h, close, zoom := w.node(header), w.node("window.close"), w.node("window.zoom")
	if h == nil || close == nil || zoom == nil {
		return false
	}
	mid := h.Frame.Y + h.Frame.Height/2
	return close.Frame.X == h.Frame.X+x && close.Frame.Y+close.Frame.Height/2 == mid && zoom.Frame.Y+zoom.Frame.Height/2 == mid
}

func TestPanesAreCardsOnTheGlassWithAGap(t *testing.T) {
	in := start(t, "macui-glass", "")

	in.eventually("at 1280 pt the cards keep 8 pt from the window edges and the window buttons sit in the sidebar header", func() bool {
		w := in.snapshotAt("1280x800").main()
		header, main := w.node("sidebar.header"), w.node("screen.main")
		return header != nil && main != nil && header.Frame.X == 8 && header.Frame.Y == 8 && main.Frame.Y == 8 && main.Frame.X+main.Frame.Width == 1280-8 && lightsOn(w, "sidebar.header", 9)
	})
	in.eventually("at 800 pt the main card keeps the same gap and reaches the top", func() bool {
		main := in.snapshotAt("800x800").main().node("screen.main")
		return main != nil && main.Frame.X == 8 && main.Frame.Y == 8 && main.Frame.Width == 800-16
	})
}

func TestLightsCentreOnTheSidebarHeaderWithALargeInterfaceFont(t *testing.T) {
	in := start(t, "macui-glass-font", "", "-interfaceFontSize", "<real>16</real>")
	in.eventually("the sidebar header grows with the interface font and the window buttons centre on it", func() bool {
		w := in.snapshotAt("1280x800").main()
		h := w.node("sidebar.header")
		return h != nil && h.Frame.Height == 43 && lightsOn(w, "sidebar.header", 9)
	})
	in.focusPlugin("agents", "agents.sidebar")
	in.snapshotAt("800x800")
	in.eventually("a narrow window hides the sidebar and the corner shows the show button", func() bool {
		in.pointer("hover", "screen.main", "--at", "20,20")
		return in.snapshot().main().has("corner.sidebar")
	})
	in.pointer("click", "corner.sidebar")
	in.eventually("in the open drawer the window buttons centre on its header", func() bool {
		w := in.snapshot().main()
		h, close := w.node("sidebar.header"), w.node("window.close")
		return h != nil && close != nil && close.Frame.Y+close.Frame.Height/2 == h.Frame.Y+h.Frame.Height/2
	})
}
