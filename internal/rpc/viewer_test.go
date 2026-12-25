package rpc_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
)

func TestViewerOfAPhoneNeverMovesTheMac(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t,
		manifestJSON("echo", `{"sections":[{"id":"echo","title":"Echo"}]}`),
		manifestJSON("alpha", `{"sections":[{"id":"alpha","title":"Alpha"}]}`)))
	ws := h.CreateWorkspace(t, "p")
	mac := h.Client(t)
	require.NoError(t, mac.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": ws.ID}, nil))
	phone := connectAs(t, h.Srv, rpc.Caller{PluginID: "remote", PID: os.Getpid()})
	press := func(section, viewer string) map[string]any {
		return map[string]any{"workspaceId": ws.ID, "slot": "echo.main", "nodeId": "n", "action": "focus", "value": section, "viewer": viewer}
	}

	require.NoError(t, phone.Call(t.Context(), "ui.event", press("alpha", "phone"), nil))
	require.NoError(t, phone.Call(t.Context(), "ui.focus", map[string]string{"workspaceId": ws.ID, "section": "alpha", "slot": "alpha.main", "viewer": "phone"}, nil))
	require.NoError(t, mac.Call(t.Context(), "ui.event", press("echo", "phone"), nil))

	for {
		select {
		case n := <-mac.Notifications():
			if n.Method != "ui.focus" {
				continue
			}
			var got struct {
				Section string `json:"section"`
			}
			require.NoError(t, json.Unmarshal(n.Params, &got))
			assert.Equal(t, "echo", got.Section)
			return
		case <-time.After(testutil.Timeout(2 * time.Second)):
			t.Fatal("the Mac's own press did not move it")
		}
	}
}
