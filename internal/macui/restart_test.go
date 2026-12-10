package macui_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
)

func (in *instance) stopNvims() {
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
}

func (in *instance) restart() {
	in.t.Helper()
	in.stopNvims()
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

func (in *instance) uiState() map[string]json.RawMessage {
	in.t.Helper()
	c, err := rpc.Dial(context.Background(), filepath.Join(in.dir, "run", "core.sock"))
	require.NoError(in.t, err)
	defer c.Close()
	var state struct {
		State map[string]json.RawMessage `json:"state"`
	}
	require.NoError(in.t, c.Call(context.Background(), "ui.state.get", map[string]string{"workspaceId": in.workspace}, &state))
	return state.State
}

func (in *instance) storedScreens() string {
	in.t.Helper()
	var value any
	if err := json.Unmarshal(in.uiState()["screens"], &value); err != nil {
		return ""
	}
	out, err := json.Marshal(value)
	require.NoError(in.t, err)
	return string(out)
}

func (in *instance) patchState(key string, value any) {
	in.t.Helper()
	c, err := rpc.Dial(context.Background(), filepath.Join(in.dir, "run", "core.sock"))
	require.NoError(in.t, err)
	defer c.Close()
	require.NoError(in.t, c.Call(context.Background(), "ui.state.patch", map[string]any{"workspaceId": in.workspace, "key": key, "value": value}, nil))
}

func TestRestartKeepsScreens(t *testing.T) {
	in := start(t, "macui-restart-screens", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.openNvim(side)
	in.cm("ui", "menu", "dock#backlog", "Move to More", "--context")
	in.eventually("Backlog leaves the dock", func() bool { return !in.snapshot().main().has("dock#backlog") })
	in.key("cmd+2")
	in.eventually("nvim has the keys again", in.nvimHasKeys(side))
	in.eventually("the screens are stored", func() bool { return strings.Contains(in.storedScreens(), "editor-nvim:") })

	in.restart()

	in.snapshotAt("1280x800")
	in.eventually("Neovim is back in front with a started nvim, the keys and its chat", func() bool {
		return in.nvimHasKeys(side)() && in.snapshot().main().has(session+"/composer/0")
	})
	assert.False(t, in.snapshot().main().has("dock#backlog"))
	in.key("cmd+1")
	in.eventually("Agents is back with its session", func() bool { return in.shows("agents:session/" + session) })
}

func TestRestartMigratesTabs(t *testing.T) {
	in := start(t, "macui-restart-tabs", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.sessionIn()
	shown := in.sessionIn("worktree=" + side)
	part := func(id, activity string) map[string]any {
		return map[string]any{"part": map[string]string{"id": id, "activity": activity}}
	}
	tabs := map[string]any{"front": 0, "recent": []string{}, "tabs": []any{map[string]any{"id": "t1", "layout": map[string]any{
		"keys": "p2",
		"root": map[string]any{"axis": "horizontal", "share": 0.5, "first": part("p1", "agents:session/"+shown), "second": part("p2", "editor-nvim:"+side)},
	}}}}
	in.patchState("screens", nil)
	in.patchState("container", tabs)

	in.restart()

	in.eventually("the nvim that had the keys is in front on the Neovim screen", in.nvimHasKeys(side))
	in.key("cmd+1")
	in.eventually("its session is on Agents", func() bool { return in.shows("agents:session/" + shown) })
	assert.Contains(t, in.uiState(), "container", "the saved tabs stay for an older build")
}

func TestRestartMigratesOldShell(t *testing.T) {
	in := start(t, "macui-restart-migrate", "")
	shown := in.sessionIn()
	in.patchState("screens", nil)
	in.patchState("container", nil)
	in.patchState("screen", "scratch")
	in.patchState("scratchRoot", in.repo)

	in.restart()

	in.eventually("Agents is in front with the old main session", func() bool { return in.shows("agents:session/" + shown) })
	in.eventually("the old keys are gone and the screens are stored", func() bool {
		state := in.uiState()
		_, screen := state["screen"]
		_, root := state["scratchRoot"]
		return !screen && !root && strings.Contains(in.storedScreens(), "editor-nvim:")
	})
}
