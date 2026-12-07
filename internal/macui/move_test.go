package macui_test

import (
	"strings"
	"testing"
)

func TestPartHeaderDropSwapsThenMovesToANewTab(t *testing.T) {
	in := start(t, "macui-part-move", "")
	first := "agents:session/" + in.sessionIn()
	second := "agents:session/" + in.newSession()
	in.key("cmd+opt+\\")
	in.partCount(2)
	empty := in.keysInPart()
	in.cm("ui", "drop", empty, "--activity", second)
	in.eventually("the second session fills the new part at the right", func() bool {
		w := in.snapshot().main()
		a, b := w.partOf(first), w.partOf(second)
		return a != nil && b != nil && a.Frame.X < b.Frame.X
	})
	w := in.snapshot().main()
	moved := strings.TrimPrefix(w.partOf(second).ID, "part#")

	in.cm("ui", "drop", w.partOf(first).ID, "--part", moved)

	in.eventually("the two parts trade places and the moved one has the keys", func() bool {
		w := in.snapshot().main()
		a, b, k := w.partOf(first), w.partOf(second), w.keysPart()
		return a != nil && b != nil && k != nil && b.Frame.X < a.Frame.X && k.Label == second
	})
	moved = strings.TrimPrefix(in.snapshot().main().partOf(second).ID, "part#")

	in.cm("ui", "drop", "tab.new", "--part", moved)

	in.eventually("the part leaves for a new tab in front", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return len(w.tabs()) == 2 && f != nil && f.ID == "tab#2" && len(w.parts()) == 1 && w.partOf(second) != nil
	})
	in.key("cmd+opt+1")
	in.eventually("tab 1 keeps only the first session", func() bool {
		w := in.snapshot().main()
		return len(w.parts()) == 1 && w.partOf(first) != nil && w.partOf(second) == nil
	})

	in.cm("ui", "menu", in.snapshot().main().partOf(first).ID+"/header", "Move to Scratch Pad", "--context")

	in.eventually("the part menu moves it onto the pad, which shows", func() bool {
		w := in.snapshot().main()
		return w.has("pad") && w.partOf(first) != nil
	})
}
