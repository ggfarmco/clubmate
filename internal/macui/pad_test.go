package macui_test

import (
	"slices"
	"strings"
	"testing"
)

func TestPadStartsEmptyAndHidingGivesTheKeysBack(t *testing.T) {
	in := start(t, "macui-pad-keys", "")
	in.partCount(1)
	in.key("cmd+opt+\\")
	in.partCount(2)
	keys := in.keysInPart()

	in.key("cmd+j")

	in.eventually("the pad is in front, empty, with the keys, its pocket raised", func() bool {
		w := in.snapshot().main()
		k := w.keysPart()
		return w.padShown() && len(w.parts()) == 1 && k != nil && k.Label == "empty" && k.ID != keys
	})
	in.look("pad-empty-1280", "1280x800")

	in.key("cmd+j")

	in.eventually("hiding the pad gives the keys back to the part they left", func() bool {
		w := in.snapshot().main()
		k := w.keysPart()
		return !w.padShown() && len(w.parts()) == 2 && k != nil && k.ID == keys
	})
}

func TestPadKeepsWhatItHolds(t *testing.T) {
	in := start(t, "macui-pad-keeps", "")
	session := in.sessionIn()
	in.sessionIn()
	in.key("cmd+j")
	in.eventually("the pad is in front", func() bool { return in.snapshot().main().padShown() })
	in.key("cmd+opt+\\")
	in.partCount(2)
	in.pointer("click", "sessions#"+session)
	in.eventually("the session shows on the pad", func() bool {
		return in.snapshot().main().partOf("agents:session/"+session) != nil
	})

	in.pointer("click", "tab#1/title")
	in.eventually("a click on a tab hides the pad first", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return !w.padShown() && f != nil && f.ID == "tab#1"
	})
	in.key("cmd+j")

	in.eventually("the pad comes back with its two parts and the session", func() bool {
		w := in.snapshot().main()
		return w.padShown() && len(w.parts()) == 2 && w.partOf("agents:session/"+session) != nil
	})

	in.key("cmd+t")
	in.eventually("a new tab has no pad of its own on screen", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return !w.padShown() && f != nil && f.ID == "tab#2" && w.partOf("agents:session/"+session) == nil
	})
	in.look("pad-per-tab-new-1280", "1280x800")
	in.key("cmd+1")
	in.eventually("back on tab 1 by its key, its pad shows as it was left", func() bool {
		w := in.snapshot().main()
		return w.padShown() && len(w.parts()) == 2 && w.partOf("agents:session/"+session) != nil
	})
}

func TestPocketOfATabWithoutATitleShowsItsPad(t *testing.T) {
	in := start(t, "macui-pad-pocket", "")
	in.key("cmd+j")
	in.eventually("the pad is in front", func() bool { return in.snapshot().main().padShown() })
	in.key("opt+cmd+t")
	in.eventually("the pad holds a terminal", func() bool {
		return slices.ContainsFunc(in.snapshot().main().parts(), func(p element) bool { return strings.HasPrefix(p.Label, "terminals:") })
	})
	in.key("cmd+j")
	for range 8 {
		in.key("cmd+t")
	}
	in.eventually("nine tabs, the first one without room for a title", func() bool {
		w := in.snapshotAt("800x700").main()
		return len(w.tabs()) == 9 && w.has("tab#1/pocket") && !w.has("tab#1/close")
	})

	in.pointer("click", "tab#1/pocket")

	in.eventually("tab 1 is in front with its pad, and no tab is closed", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return len(w.tabs()) == 9 && w.padShown() && f != nil && f.ID == "tab#1"
	})
}
