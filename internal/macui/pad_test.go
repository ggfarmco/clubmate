package macui_test

import (
	"testing"
)

func TestPadStartsEmptyAndHidingGivesTheKeysBack(t *testing.T) {
	in := start(t, "macui-pad-keys", "")
	in.partCount(1)
	in.key("cmd+opt+\\")
	in.partCount(2)
	keys := in.keysInPart()

	in.key("cmd+j")

	in.eventually("the pad is in front, empty, with the keys, the tabs dim", func() bool {
		w := in.snapshot().main()
		k := w.keysPart()
		return w.has("pad") && len(w.parts()) == 1 && k != nil && k.Label == "empty" && k.ID != keys && w.frontTab() == nil
	})
	in.look("pad-empty-1280", "1280x800")

	in.key("cmd+j")

	in.eventually("hiding the pad gives the keys back to the part they left", func() bool {
		w := in.snapshot().main()
		k := w.keysPart()
		return !w.has("pad") && len(w.parts()) == 2 && k != nil && k.ID == keys
	})
}

func TestPadKeepsWhatItHolds(t *testing.T) {
	in := start(t, "macui-pad-keeps", "")
	session := in.sessionIn()
	in.key("cmd+j")
	in.eventually("the pad is in front", func() bool { return in.snapshot().main().has("pad") })
	in.key("cmd+opt+\\")
	in.partCount(2)
	in.pointer("click", "sessions#"+session)
	in.eventually("the session shows on the pad", func() bool {
		return in.snapshot().main().partOf("agents:session/"+session) != nil
	})

	in.pointer("click", "tab#1")
	in.eventually("a click on a tab hides the pad first", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return !w.has("pad") && f != nil && f.ID == "tab#1"
	})
	in.key("cmd+j")

	in.eventually("the pad comes back with its two parts and the session", func() bool {
		w := in.snapshot().main()
		return w.has("pad") && len(w.parts()) == 2 && w.partOf("agents:session/"+session) != nil
	})

	in.key("cmd+t")
	in.eventually("a new tab has no pad of its own on screen", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return !w.has("pad") && f != nil && f.ID == "tab#2" && w.partOf("agents:session/"+session) == nil
	})
	in.look("pad-per-tab-new-1280", "1280x800")
	in.pointer("click", "tab#1")
	in.eventually("back on tab 1, its pad shows as it was left", func() bool {
		w := in.snapshot().main()
		return w.has("pad") && len(w.parts()) == 2 && w.partOf("agents:session/"+session) != nil
	})
}
