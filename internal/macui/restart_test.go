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
	noneRuns := func() bool {
		out, err := in.run("--json", "command", "run", "editor-nvim.instances")
		var list []struct {
			State string `json:"state"`
		}
		if err != nil || json.Unmarshal(out, &list) != nil {
			return false
		}
		for _, n := range list {
			if n.State != "exited" {
				return false
			}
		}
		return true
	}
	in.eventually("no nvim is running", noneRuns)
	in.cm("plugin", "restart", "editor-nvim")
	in.eventually("the plugin starts with no running nvim", noneRuns)
}

func (in *instance) restart(env ...string) {
	in.t.Helper()
	in.stopNvims()
	in.relaunch(env...)
}

func (in *instance) relaunch(env ...string) {
	in.t.Helper()
	out, err := in.script(env, "relaunch", in.name)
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

func TestRestartKeepsScreens(t *testing.T) {
	in := start(t, "macui-restart-screens", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.openNvim(side)
	in.cm("ui", "menu", "dock#terminals", "Move to More", "--context")
	in.eventually("Terminals leaves the dock", func() bool { return !in.snapshot().main().has("dock#terminals") })
	in.key("cmd+3")
	in.eventually("nvim has the keys again", in.nvimHasKeys(side))
	in.eventually("the screens are stored", func() bool { return strings.Contains(in.storedScreens(), "editor-nvim:") })

	in.restart()

	in.snapshotAt("1280x800")
	in.eventually("Neovim is back in front with a started nvim, the keys and its chat", func() bool {
		return in.nvimHasKeys(side)() && in.snapshot().main().has(session+"/composer/0")
	})
	assert.False(t, in.snapshot().main().has("dock#terminals"))
	in.key("cmd+1")
	in.eventually("Agents is back with its session", func() bool { return in.shows("agents:session/" + session) })
}
