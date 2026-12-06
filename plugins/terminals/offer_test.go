package main_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestTerminalNewFromAgentOffers(t *testing.T) {
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/terminals", "plugins/terminals/plugin.json"), testutil.OfferAgentsDir(t))
	p := h.CreateWorkspace(t, "demo")
	h.WaitSlot(t, p.ID, "terminals.sidebar", func(n sdui.Node) bool { return contains(n, "empty") })
	c := h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	var out struct {
		Session string `json:"session"`
		Offered bool   `json:"offered"`
	}
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "terminals.new", "workspaceId": p.ID, "agent": true, "caller": "agt_0123456789abcdef", "args": map[string]string{"title": "dev server"}}, &out))
	assert.True(t, out.Offered)
	assert.Equal(t, "dev server", h.GetSession(t, out.Session).Title)
	assert.Equal(t, contract.OfferRequest{Session: "agt_0123456789abcdef", Tool: contract.OfferTerminal, Label: "Show the terminal “dev server”", Detail: "started by this agent · into the split", Args: contract.OfferArgs{Terminal: out.Session}}, testutil.Offers(t, h, 1)[0])
	deadline := time.After(testutil.Timeout(time.Second))
	for {
		select {
		case n := <-c.Notifications():
			require.NotEqual(t, "ui.focus", n.Method, "an agent's terminal moved the Mac")
		case <-deadline:
			return
		}
	}
}
