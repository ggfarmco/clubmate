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

func TestBrowserHandoffStillBlocks(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.OfferAgentsDir(t))
	w := h.CreateWorkspace(t, "demo")
	app := newBrowserApp(t, h, `{"result":"done"}`)
	out, err := browserRun(t, h.Client(t), w.ID, "browser.handoff", map[string]any{"caller": browserOwner}, map[string]any{"reason": "captcha", "timeout": 60})
	require.NoError(t, err)
	assert.JSONEq(t, `{"result":"done"}`, string(out), "the call returns what the user did, not offered")
	calls := app.got()
	require.Len(t, calls, 1)
	assert.True(t, calls[0].Offered)
	assert.Equal(t, contract.OfferRequest{Session: browserOwner, Tool: contract.OfferBrowser, Label: "The browser needs you: captcha", Args: contract.OfferArgs{Timeout: 60}}, testutil.Offers(t, h, 1)[0])
	assert.Equal(t, contract.OfferEnd{Session: browserOwner, Offer: "of-1", Result: contract.HandoffDone}, testutil.EchoCalls[contract.OfferEnd](t, h, contract.CommandAgentsOfferEnd, 1)[0])
}
