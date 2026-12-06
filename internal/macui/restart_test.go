package macui_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func (in *instance) restart() {
	in.t.Helper()
	var nvims []struct {
		Session string `json:"session"`
	}
	in.json(&nvims, "command", "run", "editor-nvim.instances")
	for _, n := range nvims {
		in.cm("session", "kill", n.Session)
	}
	in.cm("plugin", "restart", "editor-nvim")
	in.eventually("the plugin starts with no nvim", func() bool {
		out, err := in.run("--json", "command", "run", "editor-nvim.instances")
		return err == nil && strings.TrimSpace(string(out)) == "[]"
	})
	out, err := in.script(nil, "relaunch", in.name)
	require.NoError(in.t, err, string(out))
	in.eventually("the workspace is shown again", func() bool {
		if _, err := in.run("workspace", "open", in.repo); err != nil {
			return false
		}
		out, err := in.run("--json", "ui", "snapshot", "--no-png", "--out", filepath.Join(in.dir, "snapshots"))
		var snap struct {
			Windows []struct {
				Title string `json:"title"`
			} `json:"windows"`
		}
		return err == nil && json.Unmarshal(out, &snap) == nil && len(snap.Windows) > 0 && strings.HasPrefix(snap.Windows[0].Title, "repo ")
	})
}

func TestRestartScratchInFrontStartsNvim(t *testing.T) {
	in := start(t, "macui-restart-scratch", "")
	in.sessionIn()
	in.key("cmd+j")
	in.eventually("nvim runs on the scratch screen", func() bool { return in.snapshot().main().has("editor-nvim.main/surface") })

	in.restart()

	in.eventually("the scratch screen is back and nvim runs again", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "scratch") != nil && w.has("editor-nvim.main/surface")
	})
}

func TestRestartNvimInSplitShowsStart(t *testing.T) {
	in := start(t, "macui-restart-split", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn("worktree=" + side)
	row := "sessions#wt:" + side
	in.eventually("the side worktree has a row", func() bool { return in.snapshot().main().has(row) })
	in.pointer("hover", row)
	in.pointer("click", "wt:"+side+"/mark/nvim", "--keys", "opt")
	in.eventually("nvim runs in the split", func() bool { return in.splitHolds("nvim:" + side) })

	in.restart()

	in.eventually("the split still holds nvim and says it is not running", func() bool {
		w := in.snapshot().main()
		return in.splitHolds("nvim:"+side) && w.has("pane.state/action") && !w.has("editor-nvim.main/surface")
	})
}

func TestRestartKeepsSplitAndDock(t *testing.T) {
	in := start(t, "macui-restart-keeps", "")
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
	in.cm("ui", "menu", "dock#backlog", "Move to More", "--context")
	in.eventually("Backlog leaves the dock", func() bool { return !in.snapshot().main().has("dock#backlog") })
	in.pointer("click", "dock#agents")
	in.eventually("the sessions are back in the sidebar", func() bool { return in.selected("sessions#" + shown.ID) })

	in.restart()

	in.eventually("the split is back", func() bool { return in.splitHolds("session:" + other.ID) })
	in.eventually("the selected session is back", func() bool { return in.selected("sessions#" + shown.ID) })
	in.eventually("the dock is back", func() bool {
		w := in.snapshot().main()
		return w.has("dock#agents") && !w.has("dock#backlog")
	})
}
