package rpc_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const legacyScreens = `{"sections":[{"id":"alpha","title":"Alpha"}],"screens":[{"id":"alpha.list","legacy":{"slot":"alpha.sidebar"}}]}`

func TestAlwaysLegacySlotIsReadableWithoutASubscriber(t *testing.T) {
	t.Setenv("ECHO_SCREEN", "alpha.list")
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", legacyScreens)))
	ws := h.CreateWorkspace(t, "demo").ID

	got := h.WaitSlot(t, ws, "alpha.sidebar", func(n sdui.Node) bool { return n.Type == "text" })

	assert.Empty(t, got.ID)
}

func TestLegacySlotEventReachesThePluginAsAScreenEvent(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", legacyScreens)))
	ws := h.CreateWorkspace(t, "demo").ID
	var got struct {
		Said  string `json:"said"`
		Event struct {
			Slot  string `json:"slot"`
			Route string `json:"route"`
		} `json:"event"`
	}

	err := h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": ws, "slot": "alpha.sidebar", "nodeId": "run", "action": "say", "value": "hi"}, &got)

	require.NoError(t, err)
	assert.Equal(t, "hi", got.Said)
	assert.Equal(t, "alpha.list", got.Event.Route)
	assert.Empty(t, got.Event.Slot)
}

func TestAgentCannotRunAConfirmActionThatTheLegacySlotCannotAsk(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, manifestJSON("alpha", legacyScreens)))
	ws := h.CreateWorkspace(t, "demo").ID
	list := sdui.Tree("jobs", []sdui.TreeItem{{ID: "a", Label: "a"}}, "")
	list.On = map[string]sdui.Action{sdui.OnSelect: {Do: sdui.DoEvent, Action: "wipe", Confirm: "Wipe it?"}}
	testutil.Eventually(t, func() bool {
		return h.PluginCall(t, "alpha", "ui.screen.render", map[string]any{"workspaceId": ws, "route": "alpha.list", "screen": sdui.Screen{Tree: list}}) == nil
	}, 5*time.Second)

	err := h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": ws, "slot": "alpha.sidebar", "nodeId": "jobs", "action": "wipe", "value": json.RawMessage(`"a"`), "agent": true}, nil)

	require.ErrorIs(t, err, rpc.ErrDenied)
}
