package plugin_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
)

func TestRestartReplacesRunningPlugin(t *testing.T) {
	h := testutil.NewHarness(t)
	p := h.CreateWorkspace(t, "demo")
	h.Start(t, testutil.EchoPluginDir(t))
	c := h.Client(t)
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
	old := h.Sup.Statuses()[0].PID
	require.NoError(t, c.Call(t.Context(), "plugin.restart", map[string]string{"id": "echo"}, nil))
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()[0]
		return st.State == "running" && st.PID != old
	}, 5*time.Second)
	assert.False(t, testutil.Alive(old))
	assert.Zero(t, h.Sup.Statuses()[0].Restarts)
	var payloads []string
	testutil.Eventually(t, func() bool {
		events, err := h.Bus.Read(t.Context(), plugin.ChangedTopic, 0, 10)
		require.NoError(t, err)
		payloads = payloads[:0]
		for _, ev := range events {
			payloads = append(payloads, string(ev.Payload))
		}
		return len(payloads) >= 3
	}, 5*time.Second)
	assert.Equal(t, []string{`{"id":"echo","running":true,"enabled":true,"state":"running","lastError":""}`, `{"id":"echo","running":false,"enabled":true,"state":"starting","lastError":""}`, `{"id":"echo","running":true,"enabled":true,"state":"running","lastError":""}`}, payloads)
	var echoed map[string]any
	require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "echo.say", "workspaceId": p.ID, "args": map[string]any{"text": "hi"}}, &echoed))
	assert.Equal(t, "echo", echoed["plugin"])
	err := c.Call(t.Context(), "plugin.restart", map[string]string{"id": "nope"}, nil)
	assert.ErrorIs(t, err, rpc.ErrNotFound)
}
