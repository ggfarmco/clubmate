package macui_test

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (w *window) emptyRow(activity string) *element {
	return w.node("part.empty/row#" + activity)
}

func TestEmptyPartListFillsAndStarts(t *testing.T) {
	in := start(t, "macui-fill-list", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	nvim := "editor-nvim:" + side

	in.eventually("the empty part has the keys and its filter", func() bool {
		w := in.snapshot().main()
		k, key := w.keysPart(), in.snapshot().key()
		return w.has("part.empty") && w.has("part.empty/all") && k != nil && k.Label == "empty" && key != nil && strings.HasPrefix(key.Focus, "part.empty")
	})
	in.look("fill-list-1280", "1280x800")

	in.key("s", "i", "d", "e")
	in.eventually("the filter holds every key and reaches the nvim of the worktree that is not started", func() bool {
		w := in.snapshot().main()
		f := w.node("part.empty/filter")
		return f != nil && f.Label == "side" && w.emptyRow(nvim) != nil
	})
	in.key("return")

	in.eventually("return starts the nvim in the part", func() bool {
		w := in.snapshot().main()
		p := w.partOf(nvim)
		return p != nil && w.surfaceIn(p) != nil && !w.has("part.empty")
	})
}

func (in *instance) newSession(args ...string) string {
	in.t.Helper()
	before := in.sessions()
	in.cm(append([]string{"command", "run", "agents.new"}, args...)...)
	return in.added(before).ID
}

func TestClickSessionKeepsNvimPair(t *testing.T) {
	in := start(t, "macui-fill-click-pair", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	first := in.sessionIn("worktree=" + side)
	in.startNvimFromRow(side)
	nvim := "editor-nvim:" + side
	in.eventually("the nvim has the keys at the right of the session", func() bool {
		k := in.snapshot().main().keysPart()
		return k != nil && k.Label == nvim
	})
	second := in.newSession("worktree=" + side)
	in.eventually("the second session opens in a new tab", func() bool {
		w := in.snapshot().main()
		f := w.frontTab()
		return f != nil && f.ID == "tab#2" && w.partOf("agents:session/"+second) != nil
	})
	in.key("cmd+1")
	in.eventually("tab 1 is back with the first session and the nvim", func() bool {
		w := in.snapshot().main()
		return w.partOf("agents:session/"+first) != nil && w.partOf(nvim) != nil
	})

	in.pointer("click", "sessions#"+second)

	in.eventually("the second session replaces the first and the nvim stays", func() bool {
		w := in.snapshot().main()
		return w.partOf("agents:session/"+second) != nil && w.partOf("agents:session/"+first) == nil && w.surfaceIn(w.partOf(nvim)) != nil
	})
}

func TestDragRowFillsPart(t *testing.T) {
	in := start(t, "macui-fill-drag", "")
	first := in.sessionIn()
	second := in.newSession()
	in.key("cmd+opt+\\")
	in.partCount(2)
	empty := in.keysInPart()

	in.cm("ui", "drop", empty, "--activity", "agents:session/"+second)

	in.eventually("the dropped session fills the empty part and it has the keys", func() bool {
		w := in.snapshot().main()
		k := w.keysPart()
		return k != nil && k.ID == empty && k.Label == "agents:session/"+second && w.partOf("agents:session/"+first) != nil
	})
}

func TestRefusedDropBlinks(t *testing.T) {
	in := start(t, "macui-fill-refused", "")
	session := in.sessionIn()
	holder := in.snapshot().main().partOf("agents:session/" + session).ID
	in.key("cmd+opt+\\")
	in.partCount(2)
	empty := in.keysInPart()

	in.cm("ui", "drop", empty, "--activity", "agents:session/"+session)

	in.eventually("the holder blinks and the status line says why", func() bool {
		w := in.snapshot().main()
		return w.has(holder+"/blink") && in.statusBar("statusbar.hints") == "Already in this tab"
	})
	w := in.snapshot().main()
	k := w.keysPart()
	assert.True(t, k != nil && k.ID == empty && k.Label == "empty", "the keys stay in the empty part")
}

func TestDeletedSessionEmptiesPart(t *testing.T) {
	in := start(t, "macui-fill-gone", "")
	session := in.sessionIn()
	in.key("cmd+opt+\\")
	in.partCount(2)
	keys := in.keysInPart()

	in.cm("command", "run", "agents.delete", "session="+session)

	in.eventually("the part of the deleted session is empty and the keys stay where they were", func() bool {
		w := in.snapshot().main()
		k := w.keysPart()
		return w.partOf("agents:session/"+session) == nil && len(w.parts()) == 2 && k != nil && k.ID == keys && w.has("part.empty")
	})
}

func (w *window) sessionPart() *element {
	return w.find(func(e element) bool {
		return strings.HasPrefix(e.ID, "part#") && !strings.Contains(e.ID, "/") && strings.HasPrefix(e.Label, "agents:session/")
	})
}

func TestStepSessionKeyFillsSessionTarget(t *testing.T) {
	in := start(t, "macui-fill-step", "")
	in.newSession()
	in.newSession()
	var first string
	in.eventually("a session is shown in the part", func() bool {
		p := in.snapshot().main().sessionPart()
		if p != nil {
			first = p.Label
		}
		return p != nil
	})

	in.key("ctrl+cmd+down")

	in.eventually("the key puts the next session in the same part", func() bool {
		w := in.snapshot().main()
		p := w.sessionPart()
		return p != nil && p.Label != first && len(w.parts()) == 1
	})
}

func TestAgentJumpMovesNothing(t *testing.T) {
	in := start(t, "macui-fill-jump", "")
	shown := in.sessionIn()
	in.newSession()

	in.cm("command", "run", "agents.jump", "n=2")
	in.cm("command", "run", "agents.step", "by=1")
	in.sessions()

	w := in.snapshot().main()
	p := w.sessionPart()
	assert.True(t, p != nil && p.Label == "agents:session/"+shown && len(w.parts()) == 1, "the part still shows the session it showed")
}

func TestHandoffSuccessorTakesThePart(t *testing.T) {
	in := start(t, "macui-fill-successor", `{"closeSleep": 500}`)
	old := in.sessionIn()
	var handed struct {
		Session string `json:"session"`
	}
	in.json(&handed, "command", "run", "agents.handoff", "session="+old)
	require.NotEmpty(t, handed.Session)

	in.eventually("the successor takes the part of the old session", func() bool {
		w := in.snapshot().main()
		return w.partOf("agents:session/"+handed.Session) != nil && w.partOf("agents:session/"+old) == nil && len(w.parts()) == 1
	})
}

func TestGfOpensNvimSplitRight(t *testing.T) {
	in := start(t, "macui-fill-gf", transcriptKeysScript)
	in.focusPlugin("agents", "agents.sidebar")
	sid := in.idleSession("Edit")
	edit := sid + "/tool/e1"
	in.pointer("click", sid+"/composer/0")
	in.focusIn(sid)
	in.stepOut("opt+cmd+up")
	in.mode("READ")
	in.key("g", "g", "j", "l", "j", "j")
	in.eventually("the bar is on the edit", in.barOn(edit))

	in.key("g", "f")

	in.eventually("the nvim opens in a new part at the right of the session and has the keys", func() bool {
		w := in.snapshot().main()
		s, k := w.partOf("agents:session/"+sid), w.keysPart()
		return len(w.parts()) == 2 && s != nil && k != nil && strings.HasPrefix(k.Label, "editor-nvim:") && k.Frame.X > s.Frame.X+s.Frame.Width-1
	})
}

func TestOpenNvimAtFourPartsIsRefused(t *testing.T) {
	in := start(t, "macui-fill-four", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	ids := []string{in.newSession("worktree=" + side), in.newSession(), in.newSession(), in.newSession()}
	var shownLabel string
	in.eventually("a session is shown", func() bool {
		p := in.snapshot().main().sessionPart()
		if p != nil {
			shownLabel = p.Label
		}
		return p != nil
	})
	var others []string
	for _, id := range ids {
		if "agents:session/"+id != shownLabel {
			others = append(others, id)
		}
	}
	for range 3 {
		in.key("cmd+opt+\\")
	}
	in.partCount(4)
	var shown []string
	for _, e := range in.snapshot().main().parts() {
		if e.Label == "empty" {
			shown = append(shown, e.ID)
		}
	}
	require.Len(t, shown, 3)
	require.Len(t, others, 3)
	for i, part := range shown {
		in.cm("ui", "drop", part, "--activity", "agents:session/"+others[i])
		in.eventually("the session fills its part", func() bool {
			return in.snapshot().main().node(part).Label != "empty"
		})
	}
	keys := in.keysInPart()
	layout := func() map[string]string {
		w := in.snapshot().main()
		out := map[string]string{}
		for _, p := range w.parts() {
			out[p.ID] = p.Label
		}
		if k := w.keysPart(); k != nil {
			out["keys"] = k.ID
		}
		return out
	}
	before := layout()
	require.Len(t, before, 5)
	require.Equal(t, keys, before["keys"])

	in.startNvimFromRow(side)

	in.eventually("the fifth part is refused with the note", func() bool {
		return in.statusBar("statusbar.hints") == "4 parts is the limit · ⌘W closes one"
	})
	testutil.Never(t, func() bool { return !maps.Equal(before, layout()) }, testutil.Timeout(time.Second))
}
