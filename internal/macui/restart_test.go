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

func (in *instance) storedContainer() string {
	in.t.Helper()
	var value any
	if err := json.Unmarshal(in.uiState()["container"], &value); err != nil {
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

func TestRestartKeepsContainer(t *testing.T) {
	in := start(t, "macui-restart-container", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	session := in.sessionIn("worktree=" + side)
	in.startNvimFromRow(side)
	nvim := "editor-nvim:" + side
	in.eventually("the nvim is drawn beside the session", func() bool {
		w := in.snapshot().main()
		return w.surfaceIn(w.partOf(nvim)) != nil
	})
	keys := in.keysInPart()
	in.key("cmd+t")
	in.key("cmd+opt+shift+\\")
	in.partCount(2)
	in.key("cmd+opt+1")
	in.key("cmd+j")
	in.key("cmd+opt+\\")
	in.partCount(2)
	in.key("cmd+j")
	in.cm("ui", "menu", "dock#backlog", "Move to More", "--context")
	in.eventually("Backlog leaves the dock", func() bool { return !in.snapshot().main().has("dock#backlog") })
	in.eventually("the container is stored", func() bool { return strings.Contains(in.storedContainer(), nvim) })

	in.restart()

	in.eventually("tab 1 is back in front with its parts, the keys and a drawn nvim", func() bool {
		w := in.snapshot().main()
		k, f := w.keysPart(), w.frontTab()
		return len(w.tabs()) == 2 && f != nil && f.ID == "tab#1" && w.partOf("agents:session/"+session) != nil &&
			k != nil && k.ID == keys && w.surfaceIn(w.partOf(nvim)) != nil
	})
	assert.False(t, in.snapshot().main().has("dock#backlog"))
	in.key("cmd+j")
	in.eventually("the pad comes back with its two parts", func() bool {
		w := in.snapshot().main()
		return w.has("pad") && len(w.parts()) == 2
	})
}

func TestRestartMigratesOldShell(t *testing.T) {
	in := start(t, "macui-restart-migrate", "")
	other := in.sessionIn()
	shown := in.sessionIn()
	in.patchState("container", nil)
	in.patchState("screen", "scratch")
	in.patchState("scratchRoot", in.repo)
	in.patchState("split", map[string]string{"kind": "session", "id": other})

	in.restart()

	in.eventually("tab 1 holds the old main session and the old split at its right; the pad is empty", func() bool {
		w := in.snapshot().main()
		a, b := w.partOf("agents:session/"+shown), w.partOf("agents:session/"+other)
		return len(w.tabs()) == 1 && !w.has("pad") && a != nil && b != nil && b.Frame.X > a.Frame.X
	})
	in.eventually("the old keys are gone and the container is stored", func() bool {
		state := in.uiState()
		_, screen := state["screen"]
		_, split := state["split"]
		_, root := state["scratchRoot"]
		return !screen && !split && !root && strings.Contains(in.storedContainer(), other)
	})
}
