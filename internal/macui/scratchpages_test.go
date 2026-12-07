package macui_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScratchDisabledOnRunPage(t *testing.T) {
	in := start(t, "macui-scratch-run-page", "")
	dir := filepath.Join(in.repo, ".clubmate", "graphs")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "step.json"), []byte(stepGraph), 0o600))
	in.cm("command", "run", "agents.graph-trust", "graph=step")
	session := in.sessionIn()
	var run struct {
		ID string `json:"id"`
	}
	in.json(&run, "command", "run", "agents.graph-run", "graph=step", "input=go")
	in.focusPlugin("agents", "agents.sidebar")
	row := "sessions#run:" + run.ID
	in.eventually("the run row is listed", func() bool { return in.snapshot().main().has(row) })
	in.pointer("click", row)
	in.eventually("the run page shows", func() bool { return in.snapshot().main().has("back") })

	in.key("cmd+j")

	in.eventually("the status line says why", func() bool {
		return in.statusBar("statusbar.hints") == "No worktree for this page"
	})
	w := in.snapshot().main()
	assert.NotNil(t, w.label("switch", "main"))
	assert.False(t, w.has(session+"/composer/0"))
}

func TestWikiEditOpensScratch(t *testing.T) {
	in := start(t, "macui-wiki-edit-scratch", "")
	args, err := json.Marshal(map[string]string{"page": "a.md", "content": "# A\n\nBody.\n", "summary": "seed"})
	require.NoError(t, err)
	in.cm("command", "run", "wiki.write", "--args", string(args))
	in.focusPlugin("wiki", "wiki.sidebar")
	row := func() *element {
		return in.snapshot().main().find(func(e element) bool { return strings.HasPrefix(e.ID, "pages#") && strings.HasSuffix(e.ID, "/a.md") })
	}
	in.eventually("the page is listed", func() bool { return row() != nil })
	in.pointer("click", row().ID)
	in.eventually("the page shows with Edit", func() bool { return in.snapshot().main().label("button", "Edit") != nil })

	in.pointer("click", "edit")

	in.eventually("the scratch screen shows nvim with the keys", func() bool {
		w := in.snapshot()
		return w.main().label("switch", "scratch") != nil && w.main().has("editor-nvim.main/surface") && w.key().Responder == "TerminalSurfaceView"
	})
}

func TestAskAsideFromSplitPromotesSession(t *testing.T) {
	in := start(t, "macui-split-aside", asideScript)
	in.focusPlugin("agents", "agents.sidebar")
	parent := in.doneWithOpenItems("Tell me about `lists`:\n\n- **rows** keep a detail")
	main := in.sessionIn()
	in.focusPlugin("agents", "agents.sidebar")
	in.treeCursorTo("sessions#" + parent)
	in.key("opt+return")
	in.eventually("the done session is in the split", func() bool { return in.splitHolds("session:" + parent) })
	in.pointer("click", parent+"/composer/0")
	require.True(t, in.selected("sessions#"+main))

	before := in.sessions()
	in.keyIn(parent, "cmd+\\")

	aside := in.added(before).ID
	in.eventually("the split's session becomes the main one with its aside beside it", func() bool {
		w := in.snapshot().main()
		return in.selected("sessions#"+parent) && w.has(aside+"/asideClose") && w.has(parent+"/composer/0") && !w.has(main+"/composer/0")
	})
}

func TestScratchStepFromColumnToIdleNvimThenReturnStartsIt(t *testing.T) {
	in := start(t, "macui-scratch-step-idle", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	home := in.sessionIn()
	in.sessionIn("worktree=" + side)
	in.key("cmd+j")
	in.eventually("nvim of the side worktree runs", func() bool { return in.snapshot().main().has("editor-nvim.main/surface") })
	in.key("ctrl+cmd+s")
	in.eventually("the drawer shows", func() bool { return in.snapshot().main().has("sidebar.drawer") })
	in.pointer("click", "sessions#"+home)
	in.eventually("the home session's pair shows with nvim not running", func() bool {
		w := in.snapshot().main()
		return w.hasPrefix(home+"/composer") && w.has("pane.state/action") && !w.has("editor-nvim.main/surface")
	})

	in.pointer("click", home+"/composer/0")
	in.eventually("the chat column has the keys", func() bool { return focusedSession(in.snapshot().key()) == home })

	in.key("opt+cmd+left")
	in.key("return")

	in.eventually("return starts nvim of the home worktree", func() bool {
		w := in.snapshot()
		return w.main().has("editor-nvim.main/surface") && w.key().Responder == "TerminalSurfaceView"
	})
}
