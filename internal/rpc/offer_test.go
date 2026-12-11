package rpc_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

func TestUIFocusFromAgentOffers(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.OfferAgentsDir(t), testutil.EchoPluginDirAs(t, manifestJSON("echo", `{"sections":[{"id":"echo","title":"Echo"}]}`)))
	p := h.CreateWorkspace(t, "demo")
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	run := map[string]any{"id": "ui.focus", "workspaceId": p.ID, "agent": true, "args": map[string]string{"section": "echo", "slot": "echo.main"}}
	assert.ErrorContains(t, c.Call(t.Context(), "command.run", run, nil), "no agent session")
	run["caller"] = browserOwner
	var res struct {
		Delivered int  `json:"delivered"`
		Offered   bool `json:"offered"`
	}
	require.NoError(t, c.Call(t.Context(), "command.run", run, &res))
	assert.True(t, res.Offered)
	assert.Equal(t, contract.OfferRequest{Session: browserOwner, Tool: contract.OfferFocus, Label: "Go to Echo", Detail: "a place in the app", Args: contract.OfferArgs{Section: "echo", Slot: "echo.main"}}, testutil.Offers(t, h, 1)[0])
	_, moved := nextFocus(c, 500*time.Millisecond)
	assert.False(t, moved)
}
