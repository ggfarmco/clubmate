package macui_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestScratchStartsNvimOnCmdJ(t *testing.T) {
	in := start(t, "macui-scratch-cmd-j", "")
	before := in.sessions()
	in.cm("command", "run", "agents.new")
	in.focusIn(in.added(before).ID)

	assert.Equal(t, []string{"menu Scratch Screen"}, in.key("cmd+j"))

	in.eventually("nvim runs and has the keys on the scratch screen", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "scratch") != nil && w.has("shell.scratch") && w.has("editor-nvim.main/surface") && in.snapshot().key().Responder == "TerminalSurfaceView"
	})
	in.look("scratch-1280", "1280x800")
	in.key("cmd+j")
	in.eventually("cmd+j gives the main screen back", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "main") != nil && !w.has("shell.scratch")
	})
}

func TestStartNvimFromRowMenuShowsScratch(t *testing.T) {
	in := start(t, "macui-scratch-row-nvim", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.focusPlugin("agents", "agents.sidebar")
	in.cm("command", "run", "agents.new", "prompt=Hello", "worktree="+side)
	row := "sessions#wt:" + side
	in.eventually("the side worktree row has a menu", func() bool {
		_, err := in.run("--json", "ui", "menu", row, "Start nvim", "--context")
		return err == nil
	})

	in.eventually("the scratch screen of that worktree shows", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "scratch") != nil && w.label("header", "nvim") != nil && w.has("editor-nvim.main/surface")
	})
}

func TestDrawerPickOnScratchShowsItsPair(t *testing.T) {
	in := start(t, "macui-scratch-drawer-pick", "")
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new")
	first := in.added(before)
	before = in.sessions()
	in.cm("command", "run", "agents.new")
	second := in.added(before)
	in.focusIn(second.ID)
	in.key("cmd+j")
	in.eventually("the scratch screen shows the second session's chat", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "scratch") != nil && w.hasPrefix(second.ID+"/composer")
	})
	in.key("ctrl+cmd+s")
	in.eventually("the drawer shows", func() bool { return in.snapshot().main().has("sidebar.drawer") })

	in.pointer("click", "sessions#"+first.ID)

	in.eventually("the screen stays scratch with the first session's chat", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "scratch") != nil && w.hasPrefix(first.ID+"/composer")
	})
	in.key("ctrl+cmd+s")
	in.eventually("the drawer shows again", func() bool { return in.snapshot().main().has("sidebar.drawer") })

	in.pointer("click", "sessions#"+second.ID, "--keys", "opt")

	in.eventually("an opt click has no split there and shows the pair", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "scratch") != nil && w.hasPrefix(second.ID+"/composer")
	})
}
