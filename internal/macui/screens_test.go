package macui_test

import (
	"os/exec"
	"strings"
	"testing"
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

func (in *instance) terminalWithKeys() string {
	s := in.snapshot()
	w := s.main()
	id, terminal := strings.CutPrefix(w.screen(), "terminals:")
	if !terminal || !w.mainHasKeys() || w.surface() == nil || s.key() == nil || s.key().Responder != "TerminalSurfaceView" {
		return ""
	}
	return id
}

func needsNvim(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("nvim"); err != nil {
		t.Skip("nvim is not on this Mac")
	}
}

func TestCodeKeySwitchesSessionAndItsEditor(t *testing.T) {
	needsNvim(t)
	in := start(t, "macui-session-editor", "")
	in.focusPlugin("agents", "agents.sidebar")
	session := "agents:session/" + in.idleSession("Hello")
	in.pointer("click", strings.TrimPrefix(session, "agents:session/")+"/composer/0")
	in.snapshotAt("1280x800")
	var editor string
	in.key("cmd+j")
	in.eventually("the editor has the keys with the session beside it", func() bool {
		editor = in.terminalWithKeys()
		return editor != "" && in.snapshot().main().node("screen.column") != nil
	})
	in.key("cmd+b")
	in.eventually("the session is hidden", func() bool { return in.snapshot().main().node("screen.column") == nil })
	in.key("cmd+b")
	in.eventually("the session is back beside the same terminal", func() bool {
		w := in.snapshot().main()
		return w.node("screen.column") != nil && w.screen() == "terminals:"+editor
	})
	in.key("cmd+j")
	in.eventually("the session is on Agents", func() bool { return in.shows(session) })
	in.key("cmd+j")
	in.eventually("the same editor is back", func() bool { return in.terminalWithKeys() == editor })
}
